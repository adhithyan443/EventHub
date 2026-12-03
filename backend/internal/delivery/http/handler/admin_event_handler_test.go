package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"

	appErrors "github.com/adhithyan443/EventHub/backend/internal/errors"
	"github.com/adhithyan443/EventHub/backend/internal/usecase/events"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMapAdminEventError_InvalidCancellationMapsToValidationError(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	mapAdminEventError(c, events.ErrInvalidCancellation)

	require.Len(t, c.Errors, 1)
	var appErr *appErrors.AppError
	require.ErrorAs(t, c.Errors[0].Err, &appErr)
	assert.Equal(t, http.StatusBadRequest, appErr.HTTPStatus)
	assert.Equal(t, "invalid cancellation settings", appErr.Message)
}
