package model

import "net/mail"

func ValidEmail(email string) bool {
	if len(email) > 254 {
		return false
	}
	// SMTP-подключение использует обычные ASCII-адреса. Домен можно передать в Punycode.
	for _, char := range email {
		if char < 33 || char > 126 {
			return false
		}
	}
	address, err := mail.ParseAddress(email)
	return err == nil && address.Address == email && address.Name == ""
}
