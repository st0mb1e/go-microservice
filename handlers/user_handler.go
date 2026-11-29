package handlers

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/gorilla/mux"

	"go-microservice/models"
	"go-microservice/services"
	"go-microservice/utils"
)

const maxUserBody = 8 << 10

type UserHandler struct {
	users       *services.UserService
	publish     func(string, int)
	reportError func(string, error)
}

func NewUserHandler(users *services.UserService, publish func(string, int), reportError func(string, error)) *UserHandler {
	return &UserHandler{users: users, publish: publish, reportError: reportError}
}

func (h *UserHandler) List(w http.ResponseWriter, _ *http.Request) {
	utils.WriteJSON(w, http.StatusOK, h.users.List())
}

func (h *UserHandler) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := userID(w, r)
	if !ok {
		return
	}
	user, exists := h.users.Get(id)
	if !exists {
		utils.WriteError(w, http.StatusNotFound, "user not found")
		return
	}
	utils.WriteJSON(w, http.StatusOK, user)
}

func (h *UserHandler) Create(w http.ResponseWriter, r *http.Request) {
	user, ok := h.readUser(w, r)
	if !ok {
		return
	}
	saved := h.users.Create(user)
	h.publish("CREATE", saved.ID)
	w.Header().Set("Location", "/api/users/"+strconv.Itoa(saved.ID))
	utils.WriteJSON(w, http.StatusCreated, saved)
}

func (h *UserHandler) Update(w http.ResponseWriter, r *http.Request) {
	id, ok := userID(w, r)
	if !ok {
		return
	}
	user, ok := h.readUser(w, r)
	if !ok {
		return
	}
	saved, exists := h.users.Update(id, user)
	if !exists {
		utils.WriteError(w, http.StatusNotFound, "user not found")
		return
	}
	h.publish("UPDATE", saved.ID)
	utils.WriteJSON(w, http.StatusOK, saved)
}

func (h *UserHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id, ok := userID(w, r)
	if !ok {
		return
	}
	if !h.users.Delete(id) {
		utils.WriteError(w, http.StatusNotFound, "user not found")
		return
	}
	h.publish("DELETE", id)
	w.WriteHeader(http.StatusNoContent)
}

func userID(w http.ResponseWriter, r *http.Request) (int, bool) {
	id, err := strconv.Atoi(mux.Vars(r)["id"])
	if err != nil || id < 1 {
		utils.WriteError(w, http.StatusBadRequest, "id must be a positive integer")
		return 0, false
	}
	return id, true
}

func (h *UserHandler) readUser(w http.ResponseWriter, r *http.Request) (models.User, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUserBody)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var user models.User
	if err := decoder.Decode(&user); err != nil {
		h.rejectBody(w, err)
		return models.User{}, false
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		h.rejectBody(w, err)
		return models.User{}, false
	}
	if err := user.Validate(); err != nil {
		h.reportError("validate_user", err)
		utils.WriteError(w, http.StatusBadRequest, err.Error())
		return models.User{}, false
	}
	return user, true
}

func (h *UserHandler) rejectBody(w http.ResponseWriter, err error) {
	status := http.StatusBadRequest
	message := "body must contain one JSON user object"
	var limit *http.MaxBytesError
	if errors.As(err, &limit) {
		status = http.StatusRequestEntityTooLarge
		message = "body exceeds 8 KiB"
	}
	h.reportError("decode_user", errors.New(message))
	utils.WriteError(w, status, message)
}
