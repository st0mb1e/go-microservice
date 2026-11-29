package models

import (
	"errors"
	"net/mail"
	"strings"
)

type User struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

func (u *User) Validate() error {
	u.Name = strings.TrimSpace(u.Name)
	u.Email = strings.TrimSpace(u.Email)
	if u.Name == "" {
		return errors.New("name is required")
	}
	address, err := mail.ParseAddress(u.Email)
	if err != nil || address.Address != u.Email {
		return errors.New("email must be a single email address")
	}
	return nil
}
