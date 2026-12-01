package organizer

import (
	"net/url"
	"regexp"
	"strings"

	appErrors "github.com/adhithyan443/EventHub/backend/internal/errors"
)

var (
	profilePhoneRegex = regexp.MustCompile(`^\+?[0-9]{7,15}$`)
	profileEmailRegex = regexp.MustCompile(`^[a-zA-Z0-9._%+\-]+@[a-zA-Z0-9.\-]+\.[a-zA-Z]{2,}$`)

	validBusinessTypes = map[string]bool{
		"Company":     true,
		"Individual":  true,
		"Partnership": true,
	}
)

type UpdateOrganizerProfileInput struct {
	BusinessName *string `json:"business_name"`
	BusinessType *string `json:"business_type"`
	Description  *string `json:"description"`
	Phone        *string `json:"phone"`
	Email        *string `json:"email"`
	Website      *string `json:"website"`

	AddressLine *string `json:"address_line"`
	City        *string `json:"city"`
	State       *string `json:"state"`
	Country     *string `json:"country"`
	PostalCode  *string `json:"postal_code"`
}

func ValidateProfileUpdateInput(input UpdateOrganizerProfileInput) error {
	var hasAnyField bool

	if input.BusinessName != nil {
		hasAnyField = true
		trimmed := strings.TrimSpace(*input.BusinessName)
		if len(trimmed) < 2 || len(trimmed) > 255 {
			return appErrors.NewValidationError("business name must be between 2 and 255 characters")
		}
	}

	if input.BusinessType != nil {
		hasAnyField = true
		trimmed := strings.TrimSpace(*input.BusinessType)
		if !validBusinessTypes[trimmed] {
			return appErrors.NewValidationError("invalid business type; must be Company, Individual, or Partnership")
		}
	}

	if input.Description != nil {
		hasAnyField = true
		trimmed := strings.TrimSpace(*input.Description)
		if len(trimmed) < 10 {
			return appErrors.NewValidationError("business description must contain at least 10 characters")
		}
	}

	if input.Phone != nil {
		hasAnyField = true
		trimmed := strings.TrimSpace(*input.Phone)
		if !profilePhoneRegex.MatchString(trimmed) {
			return appErrors.NewValidationError("invalid business phone number; must contain 7 to 15 digits (e.g. +919876543210)")
		}
	}

	if input.Email != nil {
		hasAnyField = true
		trimmed := strings.ToLower(strings.TrimSpace(*input.Email))
		if !profileEmailRegex.MatchString(trimmed) {
			return appErrors.NewValidationError("invalid business contact email address")
		}
	}

	if input.Website != nil {
		hasAnyField = true
		trimmed := strings.TrimSpace(*input.Website)
		if trimmed != "" {
			parsed, err := url.Parse(trimmed)
			if err != nil || parsed.Scheme == "" || parsed.Host == "" || !strings.Contains(parsed.Host, ".") {
				return appErrors.NewValidationError("invalid website URL format (e.g. https://example.com)")
			}
		}
	}

	if input.AddressLine != nil {
		hasAnyField = true
		trimmed := strings.TrimSpace(*input.AddressLine)
		if trimmed == "" {
			return appErrors.NewValidationError("address line cannot be empty")
		}
	}

	if input.City != nil {
		hasAnyField = true
		trimmed := strings.TrimSpace(*input.City)
		if trimmed == "" {
			return appErrors.NewValidationError("city cannot be empty")
		}
	}

	if input.State != nil {
		hasAnyField = true
		trimmed := strings.TrimSpace(*input.State)
		if trimmed == "" {
			return appErrors.NewValidationError("state cannot be empty")
		}
	}

	if input.Country != nil {
		hasAnyField = true
		trimmed := strings.TrimSpace(*input.Country)
		if trimmed == "" {
			return appErrors.NewValidationError("country cannot be empty")
		}
	}

	if input.PostalCode != nil {
		hasAnyField = true
		trimmed := strings.TrimSpace(*input.PostalCode)
		if trimmed == "" {
			return appErrors.NewValidationError("postal code cannot be empty")
		}
	}

	if !hasAnyField {
		return appErrors.NewValidationError("at least one profile or address field must be provided for update")
	}

	return nil
}

func logoExtension(contentType string) string {
	switch contentType {
	case "image/jpeg":
		return ".jpg"
	case "image/png":
		return ".png"
	case "image/webp":
		return ".webp"
	default:
		return ""
	}
}
