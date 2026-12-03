package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func TestValidation(t *testing.T) {
	for _, amount := range []int64{-1, 0, maxAmountMinor + 1} {
		if validAmount(amount) {
			t.Errorf("недопустимая сумма %d принята", amount)
		}
	}
	if !validAmount(1) || !validAmount(maxAmountMinor) {
		t.Error("границы допустимых сумм отклонены")
	}
	for _, date := range []string{"2026-02-29", "2024-2-29", "0000-01-01", "2026-11-28T12:34:00Z"} {
		if validDate(date) {
			t.Errorf("недопустимая дата %s принята", date)
		}
	}
	if !validDate("2024-02-29") {
		t.Error("дата в високосном году отклонена")
	}
}

func TestLoginLimit(t *testing.T) {
	limiter := attemptLimiter{counts: make(map[string]int)}
	now := time.Now()
	for i := 0; i < 10; i++ {
		if !limiter.allow("first", now) {
			t.Fatal("допустимая попытка была заблокирована")
		}
	}
	if limiter.allow("first", now) || !limiter.allow("second", now) || !limiter.allow("first", now.Add(time.Minute)) {
		t.Fatal("лимит не разделяет адреса или не сбрасывается через минуту")
	}
}

// Интеграционный тест поднимает настоящее HTTP API и применяет миграции к отдельной схеме.
func TestAPIWithPostgres(t *testing.T) {
	db := testDatabase(t)
	if err := migrate(t.Context(), db); err != nil {
		t.Fatal("повторный запуск миграций:", err)
	}
	zone, err := time.LoadLocation("Europe/Moscow")
	if err != nil {
		t.Fatal(err)
	}
	a := newApp(db, config{location: zone, mailMode: "log"})
	testServer := httptest.NewServer(a.routes())
	t.Cleanup(testServer.Close)
	owner := newTestClient(t, testServer.URL)
	other := newTestClient(t, testServer.URL)
	today, err := time.Parse(time.DateOnly, a.today())
	if err != nil {
		t.Fatal(err)
	}
	date := today.Format(time.DateOnly)
	yesterday := today.AddDate(0, 0, -1).Format(time.DateOnly)
	tomorrow := today.AddDate(0, 0, 1).Format(time.DateOnly)
	ownerCredentials := `{"email":"owner@example.test","password":"Example123"}`

	owner.expect(t, 200, "GET", "/health", "", nil)
	owner.expect(t, 401, "GET", "/api/me", "", nil)
	owner.expect(t, 201, "POST", "/api/auth/register", ownerCredentials, nil)
	owner.expect(t, 409, "POST", "/api/auth/register", ownerCredentials, nil)
	other.expect(t, 201, "POST", "/api/auth/register", `{"email":"other@example.test","password":"Example123"}`, nil)
	owner.expect(t, 200, "GET", "/api/me", "", nil)
	owner.expect(t, 403, "POST", "/api/clients", `{"name":"Demo"}`, map[string]string{"X-CSRF-Protection": ""})
	owner.expect(t, 403, "POST", "/api/clients", `{"name":"Demo"}`, map[string]string{"Origin": "https://another.example.test"})
	owner.expect(t, 400, "POST", "/api/clients", `{"name":"Demo","unexpected":true}`, nil)

	var c client
	owner.decode(t, &c, 201, "POST", "/api/clients", `{"name":"Demo"}`, nil)
	clientPath := fmt.Sprintf("/api/clients/%d", c.ID)
	other.expect(t, 404, "GET", clientPath, "", nil)
	other.expect(t, 404, "PATCH", clientPath, `{"archived":true}`, nil)
	other.expect(t, 404, "POST", "/api/obligations", invoiceJSON(c.ID, 3000, date), nil)
	owner.expect(t, 200, "PATCH", clientPath, `{"contacts":"demo@example.test"}`, nil)
	owner.expect(t, 400, "POST", "/api/obligations", invoiceJSON(c.ID, 3000, "2026-11-31"), nil)

	var o obligation
	owner.decode(t, &o, 201, "POST", "/api/obligations", invoiceJSON(c.ID, 3000, date), nil)
	checkState(t, o, "expected", 3000)
	path := fmt.Sprintf("/api/obligations/%d", o.ID)
	paymentsPath := path + "/payments"
	other.expect(t, 404, "GET", path, "", nil)
	other.expect(t, 404, "PATCH", path, `{"title":"Other"}`, nil)
	other.expect(t, 404, "POST", paymentsPath, `{"amount_minor":1}`, nil)
	other.expect(t, 404, "GET", paymentsPath, "", nil)
	other.expect(t, 404, "DELETE", path, "", nil)
	owner.expect(t, 400, "POST", paymentsPath, `{"amount_minor":1.5}`, nil)

	var first, retry payment
	key := map[string]string{"Idempotency-Key": "test-first"}
	owner.decode(t, &first, 201, "POST", paymentsPath, `{"amount_minor":1000}`, key)
	owner.decode(t, &retry, 200, "POST", paymentsPath, `{"amount_minor":1000}`, key)
	if first.ID != retry.ID {
		t.Fatal("повтор запроса создал вторую оплату")
	}
	owner.expect(t, 409, "POST", paymentsPath, `{"amount_minor":1001}`, key)
	owner.expect(t, 409, "POST", paymentsPath, `{"amount_minor":2001}`, nil)
	owner.expect(t, 409, "PATCH", path, `{"amount_minor":999}`, nil)
	owner.decode(t, &o, 200, "PATCH", path, `{"due_date":"`+yesterday+`"}`, nil)
	checkState(t, o, "overdue", 2000)

	var panel totals
	owner.decode(t, &panel, 200, "GET", fmt.Sprintf("/api/dashboard?client_id=%d&status=overdue&due_from=%s&due_to=%s", c.ID, yesterday, date), "", nil)
	if panel.OverdueMinor != 2000 || panel.ReceivedMinor != 1000 || panel.ExpectedMinor != 0 {
		t.Fatalf("сводка до погашения: %+v", panel)
	}
	other.decode(t, &panel, 200, "GET", "/api/dashboard", "", nil)
	if panel.OverdueMinor != 0 || panel.ReceivedMinor != 0 || panel.ExpectedMinor != 0 {
		t.Fatalf("в сводке видны чужие данные: %+v", panel)
	}

	// Одна запись просрочена, вторая станет срочной завтра. Обе создают по одному событию.
	owner.expect(t, 200, "PATCH", "/api/me", `{"reminders_enabled":true}`, nil)
	owner.expect(t, 201, "POST", "/api/obligations", invoiceJSON(c.ID, 500, tomorrow), nil)
	for i := 0; i < 2; i++ {
		if err := a.processReminders(t.Context()); err != nil {
			t.Fatal("обработка напоминаний:", err)
		}
	}
	var reminders []reminder
	owner.decode(t, &reminders, 200, "GET", "/api/reminders", "", nil)
	if len(reminders) != 2 {
		t.Fatalf("ожидались ровно два события: %+v", reminders)
	}
	events := map[string]bool{}
	for _, item := range reminders {
		events[item.Type] = true
		if item.Status != "sent" || item.Attempts != 1 || item.SentAt == nil || item.DeliveryMode == nil || *item.DeliveryMode != "log" {
			t.Fatalf("неверная запись в журнале: %+v", item)
		}
	}
	if !events["before_due"] || !events["overdue"] {
		t.Fatal("планировщик пропустил один из типов напоминаний")
	}
	other.decode(t, &reminders, 200, "GET", "/api/reminders", "", nil)
	if len(reminders) != 0 {
		t.Fatal("видны чужие напоминания")
	}

	// Два одновременных запроса на остаток. База должна принять только один.
	type paymentResult struct {
		status int
		body   []byte
		err    error
	}
	results := make(chan paymentResult, 2)
	for i := 0; i < 2; i++ {
		go func() {
			status, body, err := owner.request("POST", paymentsPath, `{"amount_minor":2000}`, nil)
			results <- paymentResult{status: status, body: body, err: err}
		}()
	}
	counts := map[int]int{}
	for i := 0; i < 2; i++ {
		result := <-results
		if result.err != nil || (result.status != 201 && result.status != 409) {
			t.Fatalf("неожиданный ответ: %d %s %v", result.status, result.body, result.err)
		}
		counts[result.status]++
	}
	if counts[201] != 1 || counts[409] != 1 {
		t.Fatalf("конкурентные оплаты: %+v", counts)
	}
	owner.decode(t, &o, 200, "GET", path, "", nil)
	checkState(t, o, "paid", 0)
	owner.decode(t, &panel, 200, "GET", "/api/dashboard", "", nil)
	if panel.ReceivedMinor != 3000 || panel.OverdueMinor != 0 || panel.ExpectedMinor != 500 {
		t.Fatalf("сводка после погашения: %+v", panel)
	}
	var payments []payment
	owner.decode(t, &payments, 200, "GET", paymentsPath, "", nil)
	if len(payments) != 2 {
		t.Fatalf("ожидались две оплаты: %+v", payments)
	}

	owner.expect(t, 200, "PATCH", clientPath, `{"archived":true}`, nil)
	owner.expect(t, 404, "POST", "/api/obligations", invoiceJSON(c.ID, 1, date), nil)
	owner.expect(t, 204, "DELETE", path, "", nil)
	owner.expect(t, 409, "PATCH", path, `{"title":"Archived"}`, nil)
	owner.expect(t, 200, "GET", paymentsPath, "", nil)
	var archived []obligation
	owner.decode(t, &archived, 200, "GET", "/api/obligations?include_archived=true&status=paid", "", nil)
	if len(archived) != 1 || archived[0].ArchivedAt == nil {
		t.Fatalf("ошибка фильтра архива: %+v", archived)
	}
	owner.expect(t, 204, "POST", "/api/auth/logout", "", nil)
	owner.expect(t, 401, "GET", "/api/me", "", nil)
	owner.expect(t, 401, "POST", "/api/auth/login", `{"email":"owner@example.test","password":"Wrong123"}`, nil)
	owner.expect(t, 200, "POST", "/api/auth/login", ownerCredentials, nil)
}

func testDatabase(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("PAYCONTROL_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("задайте PAYCONTROL_TEST_DATABASE_URL для интеграционного теста")
	}
	address, err := url.Parse(dsn)
	if err != nil || (address.Scheme != "postgres" && address.Scheme != "postgresql") {
		t.Fatal("интеграционный тест ожидает PostgreSQL URL")
	}
	base, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal("не удалось открыть тестовую БД:", dbErrorCode(err))
	}
	schema := fmt.Sprintf("paycontrol_test_%d", time.Now().UnixNano())
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	if _, err := base.ExecContext(ctx, `CREATE SCHEMA `+schema); err != nil {
		base.Close()
		t.Fatal("создание тестовой схемы:", dbErrorCode(err))
	}
	t.Cleanup(func() {
		defer base.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := base.ExecContext(ctx, `DROP SCHEMA `+schema+` CASCADE`); err != nil {
			t.Error("очистка тестовой схемы:", dbErrorCode(err))
		}
	})
	params := address.Query()
	params.Set("search_path", schema)
	address.RawQuery = params.Encode()
	db, err := sql.Open("pgx", address.String())
	if err != nil {
		t.Fatal("открытие тестовой схемы:", dbErrorCode(err))
	}
	t.Cleanup(func() { db.Close() })
	if err := migrate(ctx, db); err != nil {
		t.Fatal("миграции тестовой схемы:", err)
	}
	return db
}

type apiTestClient struct {
	http *http.Client
	base string
}

func newTestClient(t *testing.T, base string) apiTestClient {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return apiTestClient{http: &http.Client{Jar: jar, Timeout: 10 * time.Second}, base: base}
}

func (c apiTestClient) request(method, path, body string, headers map[string]string) (int, []byte, error) {
	req, err := http.NewRequest(method, c.base+path, strings.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("X-CSRF-Protection", "1")
	req.Header.Set("Content-Type", "application/json")
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	return res.StatusCode, data, err
}

func (c apiTestClient) expect(t *testing.T, want int, method, path, body string, headers map[string]string) []byte {
	t.Helper()
	status, data, err := c.request(method, path, body, headers)
	if err != nil || status != want {
		t.Fatalf("%s %s: получили %d, ожидали %d. Ответ: %s. Ошибка: %v", method, path, status, want, data, err)
	}
	return data
}

func (c apiTestClient) decode(t *testing.T, dest any, want int, method, path, body string, headers map[string]string) {
	t.Helper()
	if err := json.Unmarshal(c.expect(t, want, method, path, body, headers), dest); err != nil {
		t.Fatal("чтение ответа JSON:", err)
	}
}

func invoiceJSON(clientID, amount int64, due string) string {
	return fmt.Sprintf(`{"client_id":%d,"title":"Demo","amount_minor":%d,"due_date":%q}`, clientID, amount, due)
}

func checkState(t *testing.T, item obligation, status string, balance int64) {
	t.Helper()
	if item.Status != status || item.BalanceMinor != balance {
		t.Fatalf("ожидались %s и остаток %d, получили %+v", status, balance, item)
	}
}
