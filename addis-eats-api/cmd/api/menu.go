package main

import (
	"errors"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/menu"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/upload"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/validator"
	"io"
	"net/http"
	"strings"
)

const maxDishPriceSantim = 500_000 // 5,000.00 ETB

func checkDishPrice(v *validator.Validator, price int) {
	v.Check(price > 0, "price_santim", "must be greater than zero")
	v.Check(price <= maxDishPriceSantim, "price_santim", "must not exceed 500000 santim")
	v.Check(price%25 == 0, "price_santim", "must be a multiple of 25 santim")
}

type createDishRequest struct {
	Name        string `json:"name"`
	PriceSantim int    `json:"price_santim"`
	IsFasting   bool   `json:"is_fasting"`
	Note        string `json:"note"`
}

func (in *createDishRequest) normalise() {
	in.Name = strings.TrimSpace(in.Name)
	in.Note = strings.TrimSpace(in.Note)
}

func (in *createDishRequest) Validate(v *validator.Validator) {
	v.Check(in.Name != "", "name", "must be provided")
	v.Check(len(in.Name) <= 80, "name", "must not exceed 80 characters")
	checkDishPrice(v, in.PriceSantim)
	v.Check(len(in.Note) <= 200, "note", "must not exceed 200 characters")
}

type updateDishRequest struct {
	Name        *string `json:"name"`
	PriceSantim *int    `json:"price_santim"`
	IsFasting   *bool   `json:"is_fasting"`
	Note        *string `json:"note"`
}

func (in *updateDishRequest) Validate(v *validator.Validator) {
	if in.Name == nil && in.PriceSantim == nil && in.IsFasting == nil && in.Note == nil {
		v.AddError("dish", "at least one field must be provided")
		return
	}
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		in.Name = &name
		v.Check(name != "", "name", "must not be empty")
		v.Check(len(name) <= 80, "name", "must not exceed 80 characters")
	}
	if in.PriceSantim != nil {
		checkDishPrice(v, *in.PriceSantim)
	}
	if in.Note != nil {
		note := strings.TrimSpace(*in.Note)
		in.Note = &note
		v.Check(len(note) <= 200, "note", "must not exceed 200 characters")
	}
}

// @Summary		Health check
// @Description	Liveness probe for platforms and load balancers. Not versioned.
// @Tags			system
// @Produce		plain
// @Success		200	{string}	string	"ok"
// @Router			/health [get]
func (app *application) health(w http.ResponseWriter, r *http.Request) {
	w.Write([]byte("ok"))
}

// @Summary		List dishes
// @Description	Returns one page of dishes, optionally filtered by fasting status.
// @Description	limit defaults to 20 and is clamped to 100. The response carries
// @Description	Cache-Control and an ETag; send If-None-Match to receive 304.
// @Tags			dishes
// @Produce		json
// @Param			fasting	query		bool	false	"Only fasting (true) or non-fasting (false) dishes"
// @Param			sort	query		string	false	"Sort order"	Enums(name,-name,price,-price)	default(name)
// @Param			page	query		int		false	"Page number"	default(1)						minimum(1)
// @Param			limit	query		int		false	"Page size"		default(20)						minimum(1)	maximum(100)
// @Success		200		{object}	DishListResponse
// @Failure		400		{object}	ErrorResponse	"Unusable page, limit, sort or fasting value"
// @Failure		500		{object}	ErrorResponse
// @Router			/v1/dishes [get]
func (app *application) listDishes(w http.ResponseWriter, r *http.Request) {
	qs := r.URL.Query()

	page, limit, msg := readPage(qs)
	if msg != "" {
		app.badRequest(w, msg)
		return
	}

	sort, ok := readSort(qs, menu.SortFields, "name")
	if !ok {
		app.badRequest(w, "sort must be one of: name, -name, price, -price")
		return
	}

	filter := menu.Query{Sort: sort}
	if qs.Has("fasting") { // present but unreadable must NOT be silently ignored
		fasting, ok := readBool(qs, "fasting")
		if !ok {
			app.badRequest(w, "fasting must be true or false")
			return
		}
		filter.Fasting = &fasting
	}

	// filter + sort + page happen INSIDE the store, never as slicing in the handler
	dishes, total, err := app.dishes.Page(filter, page, limit)
	if err != nil {
		app.serverError(w, r, err)
		return
	}

	body := envelope{
		"data": dishes,
		"meta": pageMeta(page, limit, total),
	}

	if err := writeCachedJSON(w, r, body, "public, max-age=60"); err != nil {
		app.serverError(w, r, err)
	}
}

// showDish returns one dish by ID: GET /v1/dishes/{id}
//
//	@Summary	Fetch one dish
//	@Tags		dishes
//	@Produce	json
//	@Param		id	path		string	true	"Dish ID"	example(d1)
//	@Success	200	{object}	DishResponse
//	@Failure	404	{object}	ErrorResponse	"No such dish, or malformed id"
//	@Failure	500	{object}	ErrorResponse
//	@Router		/v1/dishes/{id} [get]
func (app *application) showDish(w http.ResponseWriter, r *http.Request) {
	id, err := readID(r)
	if err != nil {
		app.notFound(w, "dish not found")
		return
	}

	dish, err := app.dishes.ByID(id)
	if err != nil {
		app.handleError(w, r, err) // menu.ErrNotFound -> 404, anything else -> 500
		return
	}

	if err := writeCachedJSON(w, r, envelope{"data": dish}, "public, max-age=60"); err != nil {
		app.serverError(w, r, err)
	}
}

// createDish: POST /v1/dishes
//
//	@Summary		Create a dish
//	@Description	Creates a new dish owned by the authenticated restaurant.
//	@Tags			dishes
//	@Security		BearerAuth
//	@Accept			json
//	@Produce		json
//	@Param			dish	body		createDishRequest	true	"Dish to create"
//	@Success		201		{object}	DishResponse		"Created; Location header points at the dish"
//	@Failure		400		{object}	ErrorResponse		"Malformed JSON or unknown field"
//	@Failure		401		{object}	ErrorResponse		"Missing, invalid or expired access token"
//	@Failure		403		{object}	ErrorResponse		"Caller is not a restaurant"
//	@Failure		422		{object}	ErrorResponse		"Validation failed"
//	@Failure		429		{object}	ErrorResponse		"Rate limit exceeded"
//	@Failure		500		{object}	ErrorResponse
//	@Router			/v1/dishes [post]
func (app *application) createDish(w http.ResponseWriter, r *http.Request) {
	claims := claimsFrom(r)
	if claims == nil {
		app.invalidToken(w)
		return
	}

	var in createDishRequest
	if err := readJSON(w, r, &in); err != nil {
		app.badRequest(w, "malformed JSON body")
		return
	}

	in.normalise()
	v := validator.New()
	in.Validate(v)
	if !v.Valid() {
		app.failedValidation(w, v.Errors)
		return
	}

	d := menu.Dish{
		RestaurantID: claims.Subject,
		Name:         in.Name,
		PriceSantim:  in.PriceSantim,
		IsFasting:    in.IsFasting,
		Note:         in.Note,
	}
	if err := app.dishes.Create(&d); err != nil {
		app.serverError(w, r, err)
		return
	}

	w.Header().Set("Location", "/v1/dishes/"+d.ID)
	writeJSON(w, http.StatusCreated, envelope{"data": d})
}

// updateDish: PATCH /v1/dishes/{id}
//
//	@Summary		Update a dish
//	@Description	Updates one or more fields of a dish owned by the authenticated restaurant.
//	@Tags			dishes
//	@Security		BearerAuth
//	@Accept			json
//	@Produce		json
//	@Param			id		path		string				true	"Dish ID"
//	@Param			dish	body		updateDishRequest	true	"Fields to update"
//	@Success		200		{object}	DishResponse
//	@Failure		400		{object}	ErrorResponse	"Malformed JSON or unknown field"
//	@Failure		401		{object}	ErrorResponse	"Missing, invalid or expired access token"
//	@Failure		403		{object}	ErrorResponse	"Caller is not a restaurant"
//	@Failure		404		{object}	ErrorResponse	"No such dish, or dish belongs to another restaurant"
//	@Failure		422		{object}	ErrorResponse	"Validation failed"
//	@Failure		429		{object}	ErrorResponse	"Rate limit exceeded"
//	@Failure		500		{object}	ErrorResponse
//	@Router			/v1/dishes/{id} [patch]
func (app *application) updateDish(w http.ResponseWriter, r *http.Request) {
	claims := claimsFrom(r)
	if claims == nil {
		app.invalidToken(w)
		return
	}

	id, err := readID(r)
	if err != nil {
		app.notFound(w, "dish not found")
		return
	}

	var in updateDishRequest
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

	d, err := app.dishes.ByID(id)
	if err != nil {
		app.handleError(w, r, err)
		return
	}
	if d.RestaurantID != claims.Subject {
		app.notFound(w, "dish not found")
		return
	}

	if in.Name != nil {
		d.Name = *in.Name
	}
	if in.PriceSantim != nil {
		d.PriceSantim = *in.PriceSantim
	}
	if in.IsFasting != nil {
		d.IsFasting = *in.IsFasting
	}
	if in.Note != nil {
		d.Note = *in.Note
	}

	updated, err := app.dishes.Update(d)
	if err != nil {
		app.handleError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, envelope{"data": updated})
}

// uploadDishImage: POST /v1/dishes/{id}/image
//
//	@Summary		Upload a dish image
//	@Description	Uploads a JPEG, PNG or WebP image (max 5 MB, max 4096x4096) for a dish owned by the authenticated restaurant.
//	@Tags			dishes
//	@Security		BearerAuth
//	@Accept			mpfd
//	@Produce		json
//	@Param			id		path		string	true	"Dish ID"
//	@Param			file	formData	file	true	"Image file (JPEG, PNG or WebP)"
//	@Success		200		{object}	DishResponse
//	@Failure		400		{object}	ErrorResponse	"Missing or malformed multipart file"
//	@Failure		401		{object}	ErrorResponse	"Missing, invalid or expired access token"
//	@Failure		403		{object}	ErrorResponse	"Caller is not a restaurant"
//	@Failure		404		{object}	ErrorResponse	"No such dish, or dish belongs to another restaurant"
//	@Failure		413		{object}	ErrorResponse	"File exceeds 5 MB limit"
//	@Failure		415		{object}	ErrorResponse	"Unsupported image type"
//	@Failure		422		{object}	ErrorResponse	"Invalid or oversize image dimensions"
//	@Failure		429		{object}	ErrorResponse	"Rate limit exceeded"
//	@Failure		500		{object}	ErrorResponse
//	@Router			/v1/dishes/{id}/image [post]
func (app *application) uploadDishImage(w http.ResponseWriter, r *http.Request) {
	claims := claimsFrom(r)
	if claims == nil {
		app.invalidToken(w)
		return
	}

	id, err := readID(r)
	if err != nil {
		app.notFound(w, "dish not found")
		return
	}

	d, err := app.dishes.ByID(id)
	if err != nil {
		app.handleError(w, r, err)
		return
	}
	if d.RestaurantID != claims.Subject {
		app.notFound(w, "dish not found")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, upload.MaxMultipartBytes)
	file, _, err := r.FormFile("file")
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			app.payloadTooLarge(w, upload.ErrTooLarge.Error())
			return
		}
		app.badRequest(w, "missing or malformed multipart file")
		return
	}
	defer file.Close()

	res, err := upload.ValidateImage(file)
	if err != nil {
		app.handleError(w, r, err)
		return
	}

	if err := app.uploads.Save(res.Key, res.Reader); err != nil {
		app.serverError(w, r, err)
		return
	}

	prevKey := d.ImageKey
	d.ImageKey = res.Key
	d.ImageType = res.ContentType
	d.ImageURL = "/v1/dishes/" + d.ID + "/image"

	updated, err := app.dishes.Update(d)
	if err != nil {
		_ = app.uploads.Delete(res.Key)
		app.handleError(w, r, err)
		return
	}
	if prevKey != "" && prevKey != res.Key {
		_ = app.uploads.Delete(prevKey)
	}

	writeJSON(w, http.StatusOK, envelope{"data": updated})
}

// showDishImage: GET /v1/dishes/{id}/image
//
//	@Summary		Download a dish image
//	@Description	Serves the uploaded image for a dish by dish ID.
//	@Tags			dishes
//	@Produce		image/jpeg,image/png,image/webp
//	@Param			id	path	string	true	"Dish ID"
//	@Success		200	{file}	file
//	@Failure		404	{object}	ErrorResponse	"No such dish or image"
//	@Failure		429	{object}	ErrorResponse	"Rate limit exceeded"
//	@Failure		500	{object}	ErrorResponse
//	@Router			/v1/dishes/{id}/image [get]
func (app *application) showDishImage(w http.ResponseWriter, r *http.Request) {
	id, err := readID(r)
	if err != nil {
		app.notFound(w, "image not found")
		return
	}

	d, err := app.dishes.ByID(id)
	if err != nil {
		app.notFound(w, "image not found")
		return
	}
	if d.ImageKey == "" {
		app.notFound(w, "image not found")
		return
	}

	rc, err := app.uploads.Open(d.ImageKey)
	if err != nil {
		app.handleError(w, r, err)
		return
	}
	defer rc.Close()

	w.Header().Set("Content-Type", d.ImageType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, rc)
}
