package organizer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/adhithyan443/EventHub/backend/internal/domain"
	appErrors "github.com/adhithyan443/EventHub/backend/internal/errors"
	"github.com/google/uuid"
)

const maxLogoFileSize = 5 * 1024 * 1024

type StorageService interface {
	Upload(ctx context.Context, key string, file io.Reader, contentType string) error
	GetPresignedURL(ctx context.Context, key string) (string, error)
	Delete(ctx context.Context, key string) error
}

type ProfileUsecase struct {
	organizerRepository   domain.OrganizerRepository
	profileRepository     domain.OrganizerProfileRepository
	addressRepository     domain.OrganizerAddressRepository
	bankAccountRepository domain.OrganizerBankAccountRepository
	transactionManager    domain.TransactionManager
	storageService        StorageService
	logger                *slog.Logger
}

func NewProfileUsecase(
	organizerRepository domain.OrganizerRepository,
	profileRepository domain.OrganizerProfileRepository,
	addressRepository domain.OrganizerAddressRepository,
	bankAccountRepository domain.OrganizerBankAccountRepository,
	transactionManager domain.TransactionManager,
	storageService StorageService,
	logger *slog.Logger,
) *ProfileUsecase {
	if logger == nil {
		logger = slog.Default()
	}
	return &ProfileUsecase{
		organizerRepository:   organizerRepository,
		profileRepository:     profileRepository,
		addressRepository:     addressRepository,
		bankAccountRepository: bankAccountRepository,
		transactionManager:    transactionManager,
		storageService:        storageService,
		logger:                logger,
	}
}

func (u *ProfileUsecase) GetProfile(
	ctx context.Context,
	userID uuid.UUID,
) (*OrganizerProfileResponse, error) {
	organizer, err := u.organizerRepository.FindByUserID(userID)
	if err != nil {
		if errors.Is(err, domain.ErrOrganizerNotFound) {
			u.logger.Warn(
				"organizer_profile_access_denied",
				"user_id", userID,
				"reason", "organizer_not_found",
			)

			return nil, appErrors.NewForbiddenError(
				"organizer access required",
			)
		}

		u.logger.Error(
			"organizer_profile_organizer_lookup_failed",
			"user_id", userID,
			"error", err,
		)

		return nil, fmt.Errorf("failed to retrieve organizer")
	}

	if organizer.Status != "ACTIVE" {
		u.logger.Warn(
			"organizer_profile_access_denied",
			"user_id", userID,
			"organizer_id", organizer.ID,
			"reason", "organizer_not_active",
			"status", organizer.Status,
		)

		return nil, appErrors.NewForbiddenError(
			"organizer account is not active",
		)
	}

	profile, err := u.profileRepository.FindByOrganizerID(
		organizer.ID,
	)
	if err != nil {
		if errors.Is(err, domain.ErrOrganizerProfileNotFound) {
			u.logger.Warn(
				"organizer_profile_not_found",
				"user_id", userID,
				"organizer_id", organizer.ID,
			)

			return nil, appErrors.NewNotFoundError(
				"organizer profile not found",
			)
		}

		u.logger.Error(
			"organizer_profile_lookup_failed",
			"user_id", userID,
			"organizer_id", organizer.ID,
			"error", err,
		)

		return nil, fmt.Errorf("failed to retrieve organizer profile")
	}

	address, err := u.addressRepository.FindByOrganizerID(
		organizer.ID,
	)
	if err != nil && !errors.Is(err, domain.ErrOrganizerAddressNotFound) {
		u.logger.Error(
			"organizer_profile_address_lookup_failed",
			"user_id", userID,
			"organizer_id", organizer.ID,
			"error", err,
		)

		return nil, fmt.Errorf("failed to retrieve organizer address")
	}

	bankAccount, err := u.bankAccountRepository.FindByOrganizerID(
		organizer.ID,
	)
	if err != nil && !errors.Is(err, domain.ErrOrganizerBankAccountNotFound) {
		u.logger.Error(
			"organizer_profile_bank_account_lookup_failed",
			"user_id", userID,
			"organizer_id", organizer.ID,
			"error", err,
		)

		return nil, fmt.Errorf("failed to retrieve organizer bank account")
	}

	logoURL := u.resolveLogoURL(ctx, profile.LogoURL, organizer.ID, userID)

	response := toOrganizerProfileResponse(
		organizer,
		profile,
		address,
		bankAccount,
		logoURL,
	)

	u.logger.Info(
		"organizer_profile_retrieved",
		"user_id", userID,
		"organizer_id", organizer.ID,
	)

	return &response, nil
}

func (u *ProfileUsecase) UpdateProfile(
	ctx context.Context,
	userID uuid.UUID,
	input UpdateOrganizerProfileInput,
) (*OrganizerProfileResponse, error) {
	organizer, err := u.organizerRepository.FindByUserID(userID)
	if err != nil {
		if errors.Is(err, domain.ErrOrganizerNotFound) {
			u.logger.Warn(
				"organizer_profile_update_access_denied",
				"user_id", userID,
				"reason", "organizer_not_found",
			)
			return nil, appErrors.NewForbiddenError("organizer access required")
		}

		u.logger.Error(
			"organizer_profile_update_lookup_failed",
			"user_id", userID,
			"error", err,
		)
		return nil, fmt.Errorf("failed to retrieve organizer")
	}

	if organizer.Status != "ACTIVE" {
		u.logger.Warn(
			"organizer_profile_update_access_denied",
			"user_id", userID,
			"organizer_id", organizer.ID,
			"reason", "organizer_not_active",
			"status", organizer.Status,
		)
		return nil, appErrors.NewForbiddenError("organizer account is not active")
	}

	if err := ValidateProfileUpdateInput(input); err != nil {
		return nil, err
	}

	profile, err := u.profileRepository.FindByOrganizerID(organizer.ID)
	if err != nil {
		if errors.Is(err, domain.ErrOrganizerProfileNotFound) {
			return nil, appErrors.NewNotFoundError("organizer profile not found")
		}
		u.logger.Error(
			"organizer_profile_update_profile_find_failed",
			"user_id", userID,
			"organizer_id", organizer.ID,
			"error", err,
		)
		return nil, fmt.Errorf("failed to retrieve organizer profile")
	}

	address, err := u.addressRepository.FindByOrganizerID(organizer.ID)
	if err != nil && !errors.Is(err, domain.ErrOrganizerAddressNotFound) {
		u.logger.Error(
			"organizer_profile_update_address_find_failed",
			"user_id", userID,
			"organizer_id", organizer.ID,
			"error", err,
		)
		return nil, fmt.Errorf("failed to retrieve organizer address")
	}

	// Apply updates to profile entity
	if input.BusinessName != nil {
		profile.BusinessName = strings.TrimSpace(*input.BusinessName)
	}
	if input.BusinessType != nil {
		profile.BusinessType = strings.TrimSpace(*input.BusinessType)
	}
	if input.Description != nil {
		profile.Description = strings.TrimSpace(*input.Description)
	}
	if input.Phone != nil {
		profile.Phone = strings.TrimSpace(*input.Phone)
	}
	if input.Email != nil {
		profile.Email = strings.ToLower(strings.TrimSpace(*input.Email))
	}
	if input.Website != nil {
		profile.Website = strings.TrimSpace(*input.Website)
	}

	hasAddressUpdates := input.AddressLine != nil || input.City != nil ||
		input.State != nil || input.Country != nil || input.PostalCode != nil

	if u.transactionManager != nil {
		txErr := u.transactionManager.WithinTransaction(func(tx domain.TransactionRepositories) error {
			if err := tx.OrganizerProfileRepository().Update(profile); err != nil {
				return err
			}

			if hasAddressUpdates {
				if address == nil {
					address = &domain.OrganizerAddress{
						ID:          uuid.New(),
						OrganizerID: organizer.ID,
					}
					if input.AddressLine != nil {
						address.AddressLine = strings.TrimSpace(*input.AddressLine)
					}
					if input.City != nil {
						address.City = strings.TrimSpace(*input.City)
					}
					if input.State != nil {
						address.State = strings.TrimSpace(*input.State)
					}
					if input.Country != nil {
						address.Country = strings.TrimSpace(*input.Country)
					}
					if input.PostalCode != nil {
						address.PostalCode = strings.TrimSpace(*input.PostalCode)
					}
					if err := tx.OrganizerAddressRepository().Create(address); err != nil {
						return err
					}
				} else {
					if input.AddressLine != nil {
						address.AddressLine = strings.TrimSpace(*input.AddressLine)
					}
					if input.City != nil {
						address.City = strings.TrimSpace(*input.City)
					}
					if input.State != nil {
						address.State = strings.TrimSpace(*input.State)
					}
					if input.Country != nil {
						address.Country = strings.TrimSpace(*input.Country)
					}
					if input.PostalCode != nil {
						address.PostalCode = strings.TrimSpace(*input.PostalCode)
					}
					if err := tx.OrganizerAddressRepository().Update(address); err != nil {
						return err
					}
				}
			}

			return nil
		})

		if txErr != nil {
			u.logger.Error(
				"organizer_profile_update_transaction_failed",
				"user_id", userID,
				"organizer_id", organizer.ID,
				"error", txErr,
			)
			return nil, fmt.Errorf("failed to update organizer profile: %w", txErr)
		}
	} else {
		if err := u.profileRepository.Update(profile); err != nil {
			return nil, err
		}
		if hasAddressUpdates && address != nil {
			if err := u.addressRepository.Update(address); err != nil {
				return nil, err
			}
		}
	}

	bankAccount, _ := u.bankAccountRepository.FindByOrganizerID(organizer.ID)
	logoURL := u.resolveLogoURL(ctx, profile.LogoURL, organizer.ID, userID)

	response := toOrganizerProfileResponse(
		organizer,
		profile,
		address,
		bankAccount,
		logoURL,
	)

	u.logger.Info(
		"organizer_profile_updated_successfully",
		"user_id", userID,
		"organizer_id", organizer.ID,
	)

	return &response, nil
}

func (u *ProfileUsecase) UploadLogo(
	ctx context.Context,
	userID uuid.UUID,
	fileReader io.Reader,
	contentType string,
	fileSize int64,
) (*OrganizerProfileResponse, error) {
	if fileSize > maxLogoFileSize {
		return nil, appErrors.NewValidationError("logo must not exceed 5 MB")
	}

	ext := logoExtension(contentType)
	if ext == "" {
		return nil, appErrors.NewValidationError("invalid image type. Only JPEG, PNG, and WebP are allowed")
	}

	organizer, err := u.organizerRepository.FindByUserID(userID)
	if err != nil {
		if errors.Is(err, domain.ErrOrganizerNotFound) {
			return nil, appErrors.NewForbiddenError("organizer access required")
		}
		return nil, fmt.Errorf("failed to retrieve organizer")
	}

	if organizer.Status != "ACTIVE" {
		return nil, appErrors.NewForbiddenError("organizer account is not active")
	}

	if u.storageService == nil {
		return nil, appErrors.NewInternalError("storage service is not available")
	}

	profile, err := u.profileRepository.FindByOrganizerID(organizer.ID)
	if err != nil {
		if errors.Is(err, domain.ErrOrganizerProfileNotFound) {
			return nil, appErrors.NewNotFoundError("organizer profile not found")
		}
		return nil, fmt.Errorf("failed to retrieve organizer profile")
	}

	newKey := fmt.Sprintf("organizer-logos/%s/%s%s", organizer.ID.String(), uuid.New().String(), ext)

	if err := u.storageService.Upload(ctx, newKey, fileReader, contentType); err != nil {
		u.logger.Error(
			"organizer_logo_s3_upload_failed",
			"organizer_id", organizer.ID,
			"user_id", userID,
			"key", newKey,
			"error", err,
		)
		return nil, appErrors.NewInternalError("failed to upload image to storage")
	}

	oldKey := profile.LogoURL
	profile.LogoURL = newKey
	profile.UpdatedAt = time.Now().UTC()

	if err := u.profileRepository.Update(profile); err != nil {
		u.logger.Error(
			"organizer_logo_db_update_failed",
			"organizer_id", organizer.ID,
			"user_id", userID,
			"error", err,
		)
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		_ = u.storageService.Delete(cleanupCtx, newKey)
		return nil, appErrors.NewInternalError("failed to save organizer logo reference")
	}

	if oldKey != "" && !strings.HasPrefix(oldKey, "http://") && !strings.HasPrefix(oldKey, "https://") && strings.HasPrefix(oldKey, "organizer-logos/") {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if delErr := u.storageService.Delete(cleanupCtx, oldKey); delErr != nil {
			u.logger.Warn(
				"s3_old_organizer_logo_cleanup_failed",
				"organizer_id", organizer.ID,
				"old_key", oldKey,
				"error", delErr,
			)
		}
	}

	u.logger.Info(
		"organizer_logo_uploaded_successfully",
		"organizer_id", organizer.ID,
		"user_id", userID,
		"key", newKey,
	)

	address, _ := u.addressRepository.FindByOrganizerID(organizer.ID)
	bankAccount, _ := u.bankAccountRepository.FindByOrganizerID(organizer.ID)
	presignedLogo := u.resolveLogoURL(ctx, newKey, organizer.ID, userID)

	response := toOrganizerProfileResponse(
		organizer,
		profile,
		address,
		bankAccount,
		presignedLogo,
	)

	return &response, nil
}

func (u *ProfileUsecase) RemoveLogo(
	ctx context.Context,
	userID uuid.UUID,
) (*OrganizerProfileResponse, error) {
	organizer, err := u.organizerRepository.FindByUserID(userID)
	if err != nil {
		if errors.Is(err, domain.ErrOrganizerNotFound) {
			return nil, appErrors.NewForbiddenError("organizer access required")
		}
		return nil, fmt.Errorf("failed to retrieve organizer")
	}

	if organizer.Status != "ACTIVE" {
		return nil, appErrors.NewForbiddenError("organizer account is not active")
	}

	profile, err := u.profileRepository.FindByOrganizerID(organizer.ID)
	if err != nil {
		if errors.Is(err, domain.ErrOrganizerProfileNotFound) {
			return nil, appErrors.NewNotFoundError("organizer profile not found")
		}
		return nil, fmt.Errorf("failed to retrieve organizer profile")
	}

	oldKey := profile.LogoURL
	if oldKey != "" {
		profile.LogoURL = ""
		profile.UpdatedAt = time.Now().UTC()

		if err := u.profileRepository.Update(profile); err != nil {
			u.logger.Error(
				"organizer_logo_remove_db_failed",
				"organizer_id", organizer.ID,
				"user_id", userID,
				"error", err,
			)
			return nil, appErrors.NewInternalError("failed to remove organizer logo reference")
		}

		if u.storageService != nil && !strings.HasPrefix(oldKey, "http://") && !strings.HasPrefix(oldKey, "https://") && strings.HasPrefix(oldKey, "organizer-logos/") {
			cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer cancel()
			if delErr := u.storageService.Delete(cleanupCtx, oldKey); delErr != nil {
				u.logger.Warn(
					"s3_organizer_logo_delete_failed",
					"organizer_id", organizer.ID,
					"old_key", oldKey,
					"error", delErr,
				)
			}
		}

		u.logger.Info(
			"organizer_logo_removed_successfully",
			"organizer_id", organizer.ID,
			"user_id", userID,
		)
	}

	address, _ := u.addressRepository.FindByOrganizerID(organizer.ID)
	bankAccount, _ := u.bankAccountRepository.FindByOrganizerID(organizer.ID)

	response := toOrganizerProfileResponse(
		organizer,
		profile,
		address,
		bankAccount,
		"",
	)

	return &response, nil
}

func (u *ProfileUsecase) resolveLogoURL(
	ctx context.Context,
	rawLogo string,
	organizerID uuid.UUID,
	userID uuid.UUID,
) string {
	cleanLogo := strings.TrimSpace(rawLogo)
	if cleanLogo == "" {
		return ""
	}

	if strings.HasPrefix(cleanLogo, "http://") || strings.HasPrefix(cleanLogo, "https://") {
		return cleanLogo
	}

	if u.storageService == nil {
		return ""
	}

	presigned, err := u.storageService.GetPresignedURL(ctx, cleanLogo)
	if err != nil {
		u.logger.Warn(
			"organizer_profile_logo_presign_failed",
			"user_id", userID,
			"organizer_id", organizerID,
			"error", err,
		)
		return ""
	}

	return presigned
}
