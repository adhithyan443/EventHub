package handler

import (
	"errors"
	"io"
	"log/slog"
	"net/http"

	appErrors "github.com/adhithyan443/EventHub/backend/internal/errors"
	"github.com/adhithyan443/EventHub/backend/internal/usecase/organizer"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type OrganizerProfileHandler struct {
	usecase *organizer.ProfileUsecase
	logger  *slog.Logger
}

func NewOrganizerProfileHandler(
	usecase *organizer.ProfileUsecase,
	logger *slog.Logger,
) *OrganizerProfileHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &OrganizerProfileHandler{
		usecase: usecase,
		logger:  logger,
	}
}

func (h *OrganizerProfileHandler) GetProfile(
	ctx *gin.Context,
) {
	userID, ok := h.getUserID(ctx)
	if !ok {
		return
	}

	profile, err := h.usecase.GetProfile(ctx.Request.Context(), userID)
	if err != nil {
		ctx.Error(err)
		return
	}

	ctx.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    profile,
	})
}

func (h *OrganizerProfileHandler) UpdateProfile(
	ctx *gin.Context,
) {
	userID, ok := h.getUserID(ctx)
	if !ok {
		return
	}

	var req organizer.UpdateOrganizerProfileInput
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{
			"code":    "VALIDATION_ERROR",
			"message": "invalid request body",
		})
		return
	}

	updated, err := h.usecase.UpdateProfile(ctx.Request.Context(), userID, req)
	if err != nil {
		ctx.Error(err)
		return
	}

	ctx.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Organization profile updated successfully",
		"data":    updated,
	})
}

func (h *OrganizerProfileHandler) UploadLogo(
	ctx *gin.Context,
) {
	userID, ok := h.getUserID(ctx)
	if !ok {
		return
	}

	fileHeader, err := ctx.FormFile("logo")
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{
			"code":    "VALIDATION_ERROR",
			"message": "logo image file is required in 'logo' field",
		})
		return
	}

	if fileHeader.Size > 5*1024*1024 {
		ctx.JSON(http.StatusBadRequest, gin.H{
			"code":    "VALIDATION_ERROR",
			"message": "logo image must not exceed 5 MB",
		})
		return
	}

	file, err := fileHeader.Open()
	if err != nil {
		h.logger.Error("organizer_logo_file_open_failed", "user_id", userID, "error", err)
		ctx.Error(appErrors.NewInternalError("failed to read uploaded file"))
		return
	}
	defer file.Close()

	contentType, err := detectLogoContentType(file)
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{
			"code":    "VALIDATION_ERROR",
			"message": "invalid logo image file",
		})
		return
	}

	updated, err := h.usecase.UploadLogo(ctx.Request.Context(), userID, file, contentType, fileHeader.Size)
	if err != nil {
		ctx.Error(err)
		return
	}

	ctx.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Organization logo updated successfully",
		"data":    updated,
	})
}

func (h *OrganizerProfileHandler) RemoveLogo(
	ctx *gin.Context,
) {
	userID, ok := h.getUserID(ctx)
	if !ok {
		return
	}

	updated, err := h.usecase.RemoveLogo(ctx.Request.Context(), userID)
	if err != nil {
		ctx.Error(err)
		return
	}

	ctx.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Organization logo removed successfully",
		"data":    updated,
	})
}

func (h *OrganizerProfileHandler) getUserID(ctx *gin.Context) (uuid.UUID, bool) {
	userIDValue, exists := ctx.Get("user_id")
	if !exists {
		ctx.Error(appErrors.NewUnauthorizedError("unauthorized"))
		return uuid.Nil, false
	}

	userID, ok := userIDValue.(uuid.UUID)
	if !ok || userID == uuid.Nil {
		ctx.Error(appErrors.NewUnauthorizedError("invalid user identity"))
		return uuid.Nil, false
	}

	return userID, true
}

func detectLogoContentType(file io.ReadSeeker) (string, error) {
	buffer := make([]byte, 512)
	n, err := file.Read(buffer)
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	if n == 0 {
		return "", errors.New("empty file")
	}

	contentType := http.DetectContentType(buffer[:n])

	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return "", err
	}

	return contentType, nil
}
