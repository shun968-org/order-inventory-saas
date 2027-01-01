package httpapi

import (
	"net/http"
	"strconv"

	"example.com/order-inventory-saas/internal/platform"
)

// writeInvalidField は、クエリの項目が不正だったときの 400 を返す。
func writeInvalidField(w http.ResponseWriter, field string) {
	writeError(w, http.StatusBadRequest, "validation_failed", platform.ErrValidation.Error(),
		[]platform.ValidationError{{Field: field, Reason: "invalid"}})
}

// writeBadJSON は、リクエストの JSON を解釈できなかったときの 400 を返す。
func writeBadJSON(w http.ResponseWriter) {
	writeError(w, http.StatusBadRequest, "validation_failed", "リクエストの JSON を解釈できない", nil)
}

// parseOptionalInt64 は、省略できる整数のクエリを解釈する。空なら nil を返す。
// 整数でなければ ok が false。
func parseOptionalInt64(raw string) (v *int64, ok bool) {
	if raw == "" {
		return nil, true
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return nil, false
	}
	return &n, true
}
