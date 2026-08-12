package api

import (
	"net/http"

	"bokforing/common"

	"google.golang.org/protobuf/proto"
)

// WriteValidationError writes a protobuf-encoded ApiError response with HTTP 422.
func WriteValidationError(w http.ResponseWriter, errorKey, fallbackMessage string) {
	apiErr := &common.ApiError{
		ErrorKey: errorKey,
		Error:    fallbackMessage,
	}
	data, err := proto.Marshal(apiErr)
	if err != nil {
		http.Error(w, fallbackMessage, http.StatusUnprocessableEntity)
		return
	}
	w.Header().Set("Content-Type", "application/x-protobuf")
	w.WriteHeader(http.StatusUnprocessableEntity)
	w.Write(data)
}
