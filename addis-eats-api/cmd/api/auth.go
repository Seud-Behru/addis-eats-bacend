package main

import (
	"errors"
	"net/http"
	"strings"

	"https/github.com/Seud-Behru/addis-eats-bacend/internal/auth"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/user"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/validator"
)

type loginRequest struct {
	Phone    string `json:"phone"`
	Password string `json:"password"`
}

func (in *loginRequest) Validate(v *validator.Validator) {
	v.Check(in.Phone != "", "phone", "must be provided")
	v.Check(validator.Matches(in.Phone, validator.PhoneRx), "phone", "must be a valid TeleBirr number")
	v.Check(in.Password != "", "password", "must be provided")
	v.Check(len(in.Password) <= 72, "password", "must not exceed 72 bytes") // bcrypt's limit
}

type refreshRequest struct {
	RefreshToken string `json:"refresh_token"`
}

func (in *refreshRequest) Validate(v *validator.Validator) {
	v.Check(in.RefreshToken != "", "refresh_token", "must be provided")
	v.Check(len(in.RefreshToken) <= 200, "refresh_token", "is too long")
}

// The response shape follows OAuth 2 conventions (without being OAuth).
type TokenUser struct {
	ID   string    `json:"id"`
	Role user.Role `json:"role"`
}

type TokenData struct {
	AccessToken  string    `json:"access_token"`
	TokenType    string    `json:"token_type"`
	ExpiresIn    int       `json:"expires_in"`
	RefreshToken string    `json:"refresh_token"`
	User         TokenUser `json:"user"`
}

type TokenResponse struct {
	Data TokenData `json:"data"`
}

// normalisePhone: strip spaces and hyphens, rewrite a leading +251 as 0.
// (Moved here from order.go: logging in with +251911223344 or "0911 22 33 44"
// must find the same user.)
func normalisePhone(p string) string {
	p = strings.NewReplacer(" ", "", "-", "").Replace(p)
	if strings.HasPrefix(p, "+251") {
		p = "0" + strings.TrimPrefix(p, "+251")
	}
	return p
}

// writeTokens answers login and refresh. A token cached by a proxy is a token
// handed to the next person on that machine, so: no-store.
func (app *application) writeTokens(w http.ResponseWriter, u user.User, pair auth.Pair) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, TokenResponse{Data: TokenData{
		AccessToken:  pair.AccessToken,
		TokenType:    "Bearer",
		ExpiresIn:    pair.ExpiresIn,
		RefreshToken: pair.RefreshToken,
		User:         TokenUser{ID: u.ID, Role: u.Role}, // no phone, no hash
	}})
}

// loginFailed is the ONE response for "unknown phone" and "wrong password".
func (app *application) loginFailed(w http.ResponseWriter, r *http.Request, phone string) {
	// Warn: a flood of these means something is wrong even though each is correct.
	// Never the full number, never the password: the last two digits are enough.
	loggerFrom(r).Warn("login failed", "phone_last2", phone[len(phone)-2:])
	app.invalidCredentials(w)
}

// login: POST /v1/auth/login
//
//	@Summary		Log in
//	@Description	Exchanges a phone number and password for an access token (15 minutes)
//	@Description	and a single-use refresh token (7 days). An unknown phone and a wrong
//	@Description	password produce the same 401.
//	@Tags			auth
//	@Accept			json
//	@Produce		json
//	@Param			credentials	body		loginRequest	true	"Phone and password"
//	@Success		200			{object}	TokenResponse
//	@Failure		400			{object}	ErrorResponse	"Malformed JSON"
//	@Failure		401			{object}	ErrorResponse	"Invalid credentials"
//	@Failure		422			{object}	ErrorResponse	"Phone or password missing or malformed"
//	@Failure		429			{object}	ErrorResponse	"Rate limit exceeded"
//	@Failure		500			{object}	ErrorResponse
//	@Router			/v1/auth/login [post]
func (app *application) login(w http.ResponseWriter, r *http.Request) {
	var in loginRequest
	if err := readJSON(w, r, &in); err != nil {
		app.badRequest(w, "malformed JSON body")
		return
	}

	in.Phone = normalisePhone(in.Phone)
	v := validator.New()
	in.Validate(v)
	if !v.Valid() {
		app.failedValidation(w, v.Errors)
		return
	}

	u, err := app.users.ByPhone(in.Phone)
	if err != nil {
		if !errors.Is(err, user.ErrNotFound) {
			app.serverError(w, r, err) // a store failure is OUR problem
			return
		}
		user.BurnTime(in.Password)      // same ~60 ms as a real check
		app.loginFailed(w, r, in.Phone) // the SAME response as a wrong password
		return
	}

	if !u.PasswordMatches(in.Password) {
		app.loginFailed(w, r, in.Phone)
		return
	}

	pair, err := app.auth.NewPair(u)
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	app.writeTokens(w, u, pair)
}

// refresh: POST /v1/auth/refresh
//
//	@Summary		Refresh tokens
//	@Description	Trades a refresh token for a new pair. Each refresh token works ONCE:
//	@Description	using it returns a new pair and destroys the old one.
//	@Tags			auth
//	@Accept			json
//	@Produce		json
//	@Param			body	body		refreshRequest	true	"Refresh token"
//	@Success		200		{object}	TokenResponse
//	@Failure		400		{object}	ErrorResponse	"Malformed JSON"
//	@Failure		401		{object}	ErrorResponse	"Unknown, expired or already-used refresh token"
//	@Failure		422		{object}	ErrorResponse	"refresh_token missing"
//	@Failure		429		{object}	ErrorResponse	"Rate limit exceeded"
//	@Failure		500		{object}	ErrorResponse
//	@Router			/v1/auth/refresh [post]
func (app *application) refresh(w http.ResponseWriter, r *http.Request) {
	var in refreshRequest
	if err := readJSON(w, r, &in); err != nil {
		app.badRequest(w, "malformed JSON body")
		return
	}

	v := validator.New()
	in.Validate(v)
	if !v.Valid() {
		app.failedValidation(w, v.Errors)
		return
	}

	rt, err := app.tokens.Consume(in.RefreshToken) // looked up AND destroyed
	if err != nil {
		app.invalidCredentials(w)
		return
	}

	u, err := app.users.ByID(rt.UserID)
	if err != nil {
		if errors.Is(err, user.ErrNotFound) {
			app.invalidCredentials(w) // the account has gone since the token was issued
			return
		}
		app.serverError(w, r, err)
		return
	}

	pair, err := app.auth.NewPair(u)
	if err != nil {
		app.serverError(w, r, err)
		return
	}
	app.writeTokens(w, u, pair)
}
