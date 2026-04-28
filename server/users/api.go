package users

import (
	"net/http"
	"google.golang.org/protobuf/proto"
)

func HandleRoutes(mux *http.ServeMux, middleware func(http.Handler) http.Handler) {
	mux.Handle("GET /api/users/me", middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userCtx := GetContextUser(r.Context())
		if userCtx == nil {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		api := GetUsers()
		api.Rwlock.RLock()
		defer api.Rwlock.RUnlock()

		var protoRow *UserProtoRow
		for _, u := range api.users.Users {
			if u.Id == userCtx.ID {
				// Safely deep copy out of the lock context
				protoRow = proto.Clone(u).(*UserProtoRow)
				break
			}
		}

		if protoRow == nil {
			http.Error(w, "User not found", http.StatusNotFound)
			return
		}

		w.Header().Set("Content-Type", "application/x-protobuf")
		out, err := proto.Marshal(protoRow)
		if err != nil {
			http.Error(w, "Failed to encode protobuf", http.StatusInternalServerError)
			return
		}

		w.Write(out)
	})))
}
