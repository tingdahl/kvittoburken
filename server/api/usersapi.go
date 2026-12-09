package api

import (
	"log/slog"
	"net/http"

	"bokforing/common"
	"bokforing/users"

	"google.golang.org/protobuf/proto"
)

func HandleUserRoutes(mux *http.ServeMux, middleware func(http.Handler) http.Handler) {
	mux.Handle("GET /api/v1/users/me", middleware(http.HandlerFunc(getMe)))
}

func getMe(w http.ResponseWriter, r *http.Request) {
	userCtx := users.GetUser(r.Context())
	if userCtx == nil {
		http.Error(w, common.Unauthorized, http.StatusUnauthorized)
		return
	}

	var protoRow *users.UserProtoRow
	if userCtx.LocalSingleUser {
		protoRow = &users.UserProtoRow{
			Id:    userCtx.ID,
			Name:  userCtx.Name,
			Email: userCtx.Email,
		}
	} else {
		protoRow = users.GetUsersClient().GetUserProtoRowByID(userCtx.ID)
		if protoRow == nil {
			http.Error(w, common.UserNotFoundError, http.StatusNotFound)
			return
		}
	}

	w.Header().Set(common.ContentTypeString, common.ContentTypeApplicationProtobuf)
	out, err := proto.Marshal(protoRow)
	if err != nil {
		slog.Error(common.FailedToMarshalProtobuf, "error", err)
		http.Error(w, common.InternalServerError, http.StatusInternalServerError)
		return
	}

	w.Write(out)
}
