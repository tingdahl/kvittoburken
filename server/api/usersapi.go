package api

import (
	"net/http"

	"bokforing/users"

	"google.golang.org/protobuf/proto"
)

func HandleUserRoutes(mux *http.ServeMux, middleware func(http.Handler) http.Handler) {
	mux.Handle("GET /api/v1/users/me", middleware(http.HandlerFunc(getMe)))
}

func getMe(w http.ResponseWriter, r *http.Request) {
	userCtx := users.GetUser(r.Context())
	if userCtx == nil {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	protoRow := users.GetUsers().GetUserProtoRowByID(userCtx.ID)
	if protoRow == nil {
		http.Error(w, "User not found", http.StatusNotFound)
		return
	}

	w.Header().Set(ContentTypeString, ContentTypeApplicationProtobuf)
	out, err := proto.Marshal(protoRow)
	if err != nil {
		http.Error(w, "Failed to encode protobuf", http.StatusInternalServerError)
		return
	}

	w.Write(out)
}
