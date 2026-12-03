package handler

import (
	"encoding/csv"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func buildReportCSVFilename(prefix string, eventID *uuid.UUID) string {
	cleanPrefix := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			return r
		}
		return -1
	}, strings.ToLower(strings.TrimSpace(prefix)))
	if cleanPrefix == "" {
		cleanPrefix = "report"
	}

	dateStamp := time.Now().UTC().Format("20060102")
	if eventID != nil && *eventID != uuid.Nil {
		shortID := strings.ReplaceAll(eventID.String(), "-", "")
		if len(shortID) > 8 {
			shortID = shortID[:8]
		}
		return fmt.Sprintf("%s-event-%s-%s.csv", cleanPrefix, shortID, dateStamp)
	}
	return fmt.Sprintf("%s-%s.csv", cleanPrefix, dateStamp)
}

func streamCSVResponse(
	ctx *gin.Context,
	logger *slog.Logger,
	op string,
	filename string,
	headers []string,
	streamFn func(writeRow func([]string) error) error,
	onPreHeaderError func(error),
) {
	reqCtx := contextWithRequestID(ctx)
	headersWritten := false
	var csvWriter *csv.Writer
	var rowCount int

	initCSV := func() error {
		if headersWritten {
			return nil
		}
		ctx.Header("Content-Type", "text/csv; charset=utf-8")
		ctx.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
		ctx.Header("Cache-Control", "private, no-store")
		ctx.Status(http.StatusOK)

		// UTF-8 BOM ensures Excel decodes Unicode event/customer names accurately.
		if _, wErr := ctx.Writer.Write([]byte("\xEF\xBB\xBF")); wErr != nil {
			return wErr
		}
		csvWriter = csv.NewWriter(ctx.Writer)
		if wErr := csvWriter.Write(headers); wErr != nil {
			return wErr
		}
		headersWritten = true
		return nil
	}

	writeRow := func(row []string) error {
		if wErr := initCSV(); wErr != nil {
			return wErr
		}
		if wErr := csvWriter.Write(row); wErr != nil {
			return wErr
		}
		rowCount++
		if rowCount%50 == 0 {
			csvWriter.Flush()
			if fErr := csvWriter.Error(); fErr != nil {
				return fErr
			}
		}
		return nil
	}

	err := streamFn(writeRow)
	if err != nil {
		if !headersWritten {
			if onPreHeaderError != nil {
				onPreHeaderError(err)
			}
			return
		}
		logger.ErrorContext(reqCtx, op+"_csv_stream_interrupted",
			slog.String("request_id", getRequestID(ctx)),
			slog.Int("exported_rows", rowCount),
			slog.Any("error", err),
		)
		return
	}

	if !headersWritten {
		if wErr := initCSV(); wErr != nil {
			logger.ErrorContext(reqCtx, op+"_csv_header_write_failed",
				slog.String("request_id", getRequestID(ctx)),
				slog.Any("error", wErr),
			)
			return
		}
	}

	csvWriter.Flush()
	if fErr := csvWriter.Error(); fErr != nil {
		logger.ErrorContext(reqCtx, op+"_csv_flush_failed",
			slog.String("request_id", getRequestID(ctx)),
			slog.Int("exported_rows", rowCount),
			slog.Any("error", fErr),
		)
		return
	}

	logger.InfoContext(reqCtx, op+"_csv_exported",
		slog.String("request_id", getRequestID(ctx)),
		slog.String("filename", filename),
		slog.Int("exported_rows", rowCount),
	)
}
