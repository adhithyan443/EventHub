package auth

import "testing"

func TestValidateFullName(t *testing.T) {
	tests := []struct {
		name     string
		fullName string
		want     bool
	}{
		{"Valid name", "Adhithyan", true},
		{"Valid full name", "Adhithyan Raj", true},
		{"Name with leading spaces", " Adhithyan", true},
		{"Name with trailing spaces", "Adhithyan ", true},
		{"Empty name", "", false},
		{"Single character", "A", false},
		{"Name with numbers", "Adhithyan123", false},
		{"Name with special characters", "Adhithyan@", false},
		{"Name with multiple spaces", "Adhithyan  Raj", false},
		{"Name exceeding 50 characters", "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxy", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := validateFullName(tt.fullName)

			if got != tt.want {
				t.Errorf("validateFullName(%q) = %v, want %v",
					tt.fullName, got, tt.want)
			}
		})
	}
}

func TestValidateEmail(t *testing.T) {
	tests := []struct {
		name  string
		email string
		want  bool
	}{
		{"Valid email", "adhithyan@gmail.com", true},
		{"Valid email with subdomain", "user@mail.example.com", true},
		{"Valid email with numbers", "user123@gmail.com", true},
		{"Email with leading spaces", " user@gmail.com", true},
		{"Email with trailing spaces", "user@gmail.com ", true},
		{"Empty email", "", false},
		{"Missing @ symbol", "usergmail.com", false},
		{"Missing username", "@gmail.com", false},
		{"Missing domain", "user@", false},
		{"Missing domain extension", "user@gmail", false},
		{"Multiple @ symbols", "user@@gmail.com", false},
		{"Invalid domain", "user@g mail.com", false},
		{"Missing username and domain", "@", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := validateEmail(tt.email)

			if got != tt.want {
				t.Errorf("validateEmail(%q) = %v, want %v",
					tt.email, got, tt.want)
			}
		})
	}
}

func TestValidatePhone(t *testing.T) {
	tests := []struct {
		name  string
		phone string
		want  bool
	}{
		{"Valid number starting with 6", "6123456789", true},
		{"Valid number starting with 7", "7123456789", true},
		{"Valid number starting with 8", "8123456789", true},
		{"Valid number starting with 9", "9123456789", true},
		{"Number with leading spaces", " 9876543210", true},
		{"Number with trailing spaces", "9876543210 ", true},
		{"Empty number", "", false},
		{"Less than 10 digits", "987654321", false},
		{"More than 10 digits", "98765432101", false},
		{"Starting with 5", "5123456789", false},
		{"Contains alphabets", "98765abc10", false},
		{"Contains special characters", "98765-43210", false},
		{"Contains country code", "+919876543210", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := validatePhone(tt.phone)

			if got != tt.want {
				t.Errorf("validatePhone(%q) = %v, want %v",
					tt.phone, got, tt.want)
			}
		})
	}
}