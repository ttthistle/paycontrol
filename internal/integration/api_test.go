package integration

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

	"github.com/alesya-vorobyeva/paycontrol/internal/httpapi"
	"github.com/alesya-vorobyeva/paycontrol/internal/model"
	"github.com/alesya-vorobyeva/paycontrol/internal/postgres"
	"github.com/alesya-vorobyeva/paycontrol/internal/service"
	"github.com/alesya-vorobyeva/paycontrol/migrations"
)

// Интеграционный тест поднимает настоящее HTTP API и применяет миграции к отдельной схеме.
func TestAPIWithPostgres(t *testing.T) {
	db := testDatabase(t)
	if err := migrations.Apply(t.Context(), db); err != nil {
		t.Fatal("повторный запуск миграций:", err)
	}
	zone, err := time.LoadLocation("Europe/Moscow")
	if err != nil {
		t.Fatal(err)
	}
	store := postgres.New(db)
	svc := service.New(store, zone)
	worker := service.NewReminderWorker(store, zone, time.Minute, "log", nil)
	testServer := httptest.NewServer(httpapi.New(svc, false).Routes())
	t.Cleanup(testServer.Close)
	owner := newTestClient(t, testServer.URL)
	other := newTestClient(t, testServer.URL)
	today, err := time.Parse(time.DateOnly, time.Now().In(zone).Format(time.DateOnly))
	if err != nil {
		t.Fatal(err)
	}
	date := today.Format(time.DateOnly)
	yesterday := today.AddDate(0, 0, -1).Format(time.DateOnly)
	tomorrow := today.AddDate(0, 0, 1).Format(time.DateOnly)
	ownerCredentials := `{"email":"owner@example.test","password":"Example123"}`

	owner.expect(t, 200, "GET", "/health", "", nil)
	owner.expect(t, 401, "GET", "/api/me", "", nil)
	owner.expect(t, 400, "POST", "/api/auth/register", `{"email":"owner@example.test","password":"Example123","password_confirmation":"Different123"}`, nil)
	owner.expect(t, 201, "POST", "/api/auth/register", `{"email":"owner@example.test","password":"Example123","password_confirmation":"Example123"}`, nil)
	owner.expect(t, 409, "POST", "/api/auth/register", ownerCredentials, nil)
	other.expect(t, 201, "POST", "/api/auth/register", `{"email":"other@example.test","password":"Example123"}`, nil)
	owner.expect(t, 200, "GET", "/api/me", "", nil)
	var profile model.User
	owner.decode(t, &profile, 200, "PATCH", "/api/me", `{"display_name":"  Тестовый профиль  "}`, nil)
	if profile.DisplayName != "Тестовый профиль" || profile.RemindersEnabled {
		t.Fatalf("неверные настройки профиля: %+v", profile)
	}
	owner.expect(t, 403, "POST", "/api/clients", `{"name":"Demo"}`, map[string]string{"X-CSRF-Protection": ""})
	owner.expect(t, 403, "POST", "/api/clients", `{"name":"Demo"}`, map[string]string{"Origin": "https://another.example.test"})
	owner.expect(t, 400, "POST", "/api/clients", `{"name":"Demo","unexpected":true}`, nil)

	var c model.Client
	owner.decode(t, &c, 201, "POST", "/api/clients", `{"name":"Demo","phone":" +7 (900) 000-00-01 ","email":" contact@example.test ","notes":"  Связаться после обеда  "}`, nil)
	if c.Phone != "+7 (900) 000-00-01" || c.Email != "contact@example.test" || c.Notes != "Связаться после обеда" {
		t.Fatalf("контакты клиента сохранились некорректно: %+v", c)
	}
	clientPath := fmt.Sprintf("/api/clients/%d", c.ID)
	other.expect(t, 404, "GET", clientPath, "", nil)
	other.expect(t, 404, "PATCH", clientPath, `{"archived":true}`, nil)
	other.expect(t, 404, "POST", "/api/obligations", invoiceJSON(c.ID, 3000, date), nil)
	owner.expect(t, 400, "PATCH", clientPath, `{"email":"incorrect"}`, nil)
	owner.expect(t, 200, "PATCH", clientPath, `{"contacts":"Telegram: @demo"}`, nil)
	owner.decode(t, &c, 200, "PATCH", clientPath, `{"email":""}`, nil)
	if c.Phone != "+7 (900) 000-00-01" || c.Email != "" || c.Contacts != "Telegram: @demo" || c.Notes != "Связаться после обеда" {
		t.Fatalf("при очистке почты изменились другие контакты: %+v", c)
	}
	owner.decode(t, &c, 200, "PATCH", clientPath, `{"notes":""}`, nil)
	if c.Notes != "" {
		t.Fatal("примечание клиента не очищено")
	}
	owner.expect(t, 400, "POST", "/api/obligations", invoiceJSON(c.ID, 3000, "2026-11-31"), nil)

	var o model.Obligation
	owner.decode(t, &o, 201, "POST", "/api/obligations", invoiceJSON(c.ID, 3000, date), nil)
	checkState(t, o, "expected", 3000)
	path := fmt.Sprintf("/api/obligations/%d", o.ID)
	owner.decode(t, &o, 200, "PATCH", path, `{"notes":"  Согласовать макет\nПроверить оплату  "}`, nil)
	if o.Notes != "Согласовать макет\nПроверить оплату" {
		t.Fatalf("примечание заказа сохранилось некорректно: %q", o.Notes)
	}
	paymentsPath := path + "/payments"
	other.expect(t, 404, "GET", path, "", nil)
	other.expect(t, 404, "PATCH", path, `{"title":"Other"}`, nil)
	other.expect(t, 404, "POST", paymentsPath, `{"amount_minor":1}`, nil)
	other.expect(t, 404, "GET", paymentsPath, "", nil)
	other.expect(t, 404, "DELETE", path, "", nil)
	owner.expect(t, 400, "POST", paymentsPath, `{"amount_minor":1.5}`, nil)

	var first, retry model.Payment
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
	if o.Notes != "Согласовать макет\nПроверить оплату" {
		t.Fatalf("примечание изменилось вместе со сроком: %q", o.Notes)
	}

	var panel model.Dashboard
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
	owner.decode(t, &profile, 200, "GET", "/api/me", "", nil)
	if profile.DisplayName != "Тестовый профиль" || !profile.RemindersEnabled {
		t.Fatalf("настройки профиля сохранились некорректно: %+v", profile)
	}
	var upcoming model.Obligation
	owner.decode(t, &upcoming, 201, "POST", "/api/obligations", invoiceJSON(c.ID, 500, tomorrow), nil)
	for i := 0; i < 2; i++ {
		if err := worker.RunOnce(t.Context()); err != nil {
			t.Fatal("обработка напоминаний:", err)
		}
	}
	var reminders []model.Reminder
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
	var payments []model.Payment
	owner.decode(t, &payments, 200, "GET", paymentsPath, "", nil)
	if len(payments) != 2 {
		t.Fatalf("ожидались две оплаты: %+v", payments)
	}

	editedPaymentPath := fmt.Sprintf("%s/%d", paymentsPath, first.ID)
	other.expect(t, 404, "PATCH", editedPaymentPath, `{"amount_minor":900}`, nil)
	owner.expect(t, 409, "PATCH", editedPaymentPath, `{"amount_minor":1001}`, nil)
	owner.decode(t, &first, 200, "PATCH", editedPaymentPath,
		`{"amount_minor":900,"paid_at":"`+yesterday+`T12:00:00+03:00"}`, nil)
	if first.AmountMinor != 900 || first.PaidAt.In(zone).Format(time.DateOnly) != yesterday {
		t.Fatalf("оплата не обновилась: %+v", first)
	}
	owner.decode(t, &o, 200, "GET", path, "", nil)
	checkState(t, o, "overdue", 100)
	owner.expect(t, 200, "PATCH", editedPaymentPath, `{"amount_minor":1000}`, nil)

	owner.expect(t, 200, "PATCH", clientPath, `{"archived":true}`, nil)
	owner.expect(t, 409, "DELETE", clientPath, "", nil)
	owner.decode(t, &c, 200, "PATCH", clientPath, `{"archived":false}`, nil)
	if c.ArchivedAt != nil {
		t.Fatal("клиент остался в архиве после восстановления")
	}
	owner.expect(t, 200, "PATCH", clientPath, `{"archived":true}`, nil)
	owner.expect(t, 404, "POST", "/api/obligations", invoiceJSON(c.ID, 1, date), nil)
	owner.expect(t, 204, "DELETE", path, "", nil)
	owner.expect(t, 409, "PATCH", editedPaymentPath, `{"amount_minor":900}`, nil)
	owner.expect(t, 409, "DELETE", editedPaymentPath, "", nil)
	owner.expect(t, 409, "PATCH", path, `{"title":"Archived"}`, nil)
	owner.expect(t, 200, "GET", paymentsPath, "", nil)
	var archived []model.Obligation
	owner.decode(t, &archived, 200, "GET", "/api/obligations?include_archived=true&status=paid", "", nil)
	if len(archived) != 1 || archived[0].ArchivedAt == nil {
		t.Fatalf("ошибка фильтра архива: %+v", archived)
	}
	other.expect(t, 404, "POST", path+"/restore", "", nil)
	owner.expect(t, 204, "POST", path+"/restore", "", nil)
	owner.expect(t, 204, "POST", path+"/restore", "", nil)
	var activeOrders []model.Obligation
	owner.decode(t, &activeOrders, 200, "GET", "/api/obligations?status=paid", "", nil)
	if len(activeOrders) != 1 || activeOrders[0].ID != o.ID || activeOrders[0].ArchivedAt != nil || activeOrders[0].PaidMinor != 3000 {
		t.Fatalf("заказ не вернулся в активный список с оплатами: %+v", activeOrders)
	}
	owner.decode(t, &payments, 200, "GET", paymentsPath, "", nil)
	if len(payments) != 2 {
		t.Fatalf("история оплат после восстановления изменилась: %+v", payments)
	}
	// Удаляется только выбранная запись из своего заказа. Остаток и сводка обновляются.
	other.expect(t, 404, "DELETE", editedPaymentPath, "", nil)
	wrongOrderPaymentPath := fmt.Sprintf("/api/obligations/%d/payments/%d", upcoming.ID, first.ID)
	owner.expect(t, 404, "DELETE", wrongOrderPaymentPath, "", nil)
	owner.expect(t, 204, "DELETE", editedPaymentPath, "", nil)
	owner.expect(t, 404, "DELETE", editedPaymentPath, "", nil)
	owner.decode(t, &payments, 200, "GET", paymentsPath, "", nil)
	if len(payments) != 1 || payments[0].ID == first.ID || payments[0].AmountMinor != 2000 {
		t.Fatalf("удалилась не та оплата: %+v", payments)
	}
	owner.decode(t, &o, 200, "GET", path, "", nil)
	checkState(t, o, "overdue", 1000)
	owner.decode(t, &panel, 200, "GET", "/api/dashboard", "", nil)
	if panel.ReceivedMinor != 2000 || panel.OverdueMinor != 1000 || panel.ExpectedMinor != 500 {
		t.Fatalf("сводка после удаления оплаты: %+v", panel)
	}
	permanentPath := path + "/permanent"
	other.expect(t, 404, "DELETE", permanentPath, "", nil)
	owner.expect(t, 204, "DELETE", permanentPath, "", nil)
	owner.expect(t, 404, "GET", path, "", nil)
	owner.expect(t, 200, "GET", clientPath, "", nil)
	var paymentCount, reminderCount int
	err = db.QueryRowContext(t.Context(), `SELECT
		(SELECT count(*) FROM payments WHERE obligation_id = $1),
		(SELECT count(*) FROM reminders WHERE obligation_id = $1)`, o.ID).Scan(&paymentCount, &reminderCount)
	if err != nil || paymentCount != 0 || reminderCount != 0 {
		t.Fatalf("записи удалённого заказа остались в базе: оплаты %d, напоминания %d, ошибка %v", paymentCount, reminderCount, err)
	}
	owner.decode(t, &panel, 200, "GET", "/api/dashboard", "", nil)
	if panel.ReceivedMinor != 0 || panel.ExpectedMinor != 500 {
		t.Fatalf("после удаления изменилась сводка других заказов: %+v", panel)
	}
	owner.decode(t, &c, 201, "POST", "/api/clients", `{"name":"Без заказов"}`, nil)
	unusedClientPath := fmt.Sprintf("/api/clients/%d", c.ID)
	other.expect(t, 404, "DELETE", unusedClientPath, "", nil)
	owner.expect(t, 204, "DELETE", unusedClientPath, "", nil)
	owner.expect(t, 404, "GET", unusedClientPath, "", nil)
	owner.decode(t, &c, 201, "POST", "/api/clients", `{"name":"Архив без заказов"}`, nil)
	unusedClientPath = fmt.Sprintf("/api/clients/%d", c.ID)
	owner.expect(t, 200, "PATCH", unusedClientPath, `{"archived":true}`, nil)
	other.expect(t, 404, "DELETE", unusedClientPath, "", nil)
	owner.expect(t, 204, "DELETE", unusedClientPath, "", nil)
	owner.expect(t, 404, "GET", unusedClientPath, "", nil)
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
		t.Fatal("не удалось открыть тестовую БД:", postgres.ErrorCode(err))
	}
	schema := fmt.Sprintf("paycontrol_test_%d", time.Now().UnixNano())
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	if _, err := base.ExecContext(ctx, `CREATE SCHEMA `+schema); err != nil {
		base.Close()
		t.Fatal("создание тестовой схемы:", postgres.ErrorCode(err))
	}
	t.Cleanup(func() {
		defer base.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := base.ExecContext(ctx, `DROP SCHEMA `+schema+` CASCADE`); err != nil {
			t.Error("очистка тестовой схемы:", postgres.ErrorCode(err))
		}
	})
	params := address.Query()
	params.Set("search_path", schema)
	address.RawQuery = params.Encode()
	db, err := sql.Open("pgx", address.String())
	if err != nil {
		t.Fatal("открытие тестовой схемы:", postgres.ErrorCode(err))
	}
	t.Cleanup(func() { db.Close() })
	if err := migrations.Apply(ctx, db); err != nil {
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

func checkState(t *testing.T, item model.Obligation, status string, balance int64) {
	t.Helper()
	if item.Status != status || item.BalanceMinor != balance {
		t.Fatalf("ожидались %s и остаток %d, получили %+v", status, balance, item)
	}
}
