package main

import (
	"fmt"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/menu"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/order"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

// config holds settings read from the environment.
type config struct {
	origins []string // allowed CORS origins
}

type application struct {
	config config
	logger *log.Logger
	dishes menu.DishReader
	orders order.Store
}



 





func main (){

	fmt.Println("hellow world")

// Build the shelf
		app := &application{
		config: config{origins: readOrigins()},
		logger: log.New(os.Stdout, "", log.LstdFlags),
		dishes: menu.NewMemoryStore(),
		orders: order.NewMemoryStore(), // NEW: the store was never created
	}

	// Read the address from the environment, with a default
	addr := os.Getenv("API_ADDR")
	if addr == "" {
		addr = ":8080"
	}

	// Build the server with timeouts
	srv := &http.Server{
		Addr:         addr,
		Handler:      app.routes(),
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  time.Minute,
	}

	// Open the doors and stay open
	log.Printf("listening on %s", addr)
	log.Fatal(srv.ListenAndServe())


}

// readOrigins reads CORS_ORIGINS="http://localhost:3000,https://addiseats.et".
// Configure the origins even in development; do not fall back to "*".
func readOrigins() []string {
	raw := os.Getenv("CORS_ORIGINS")
	if raw == "" {
		return []string{"http://localhost:3000"}
	}

	var origins []string
	for _, o := range strings.Split(raw, ",") {
		if o = strings.TrimSpace(o); o != "" {
			origins = append(origins, o)
		}
	}
	return origins
}


/*func health(w http.ResponseWriter, r *http.Request) {
	w.Write([]byte("ok"))
}

type Handler interface {
    ServeHTTP(w http.ResponseWriter, r *http.Request)
}
type menuHandler struct {
	dishes []menu.Dish   // ← the fridge
}

func (h menuHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// h.dishes is right here, no globals needed
}

func getDeliveryFee(area string) (int, error) {
	fees := map[string]int{
		"Bole": 3000, "Kazanchis": 3500,
		"Piassa": 4000, "Megenagna": 4500,
	}

	fee, ok := fees[area] // comma-ok: 0, false
	if !ok {
		return 0, fmt.Errorf("unserved area: %s", area)
	}

	delete(fees, "Piassa")
	fmt.Println(len(fees))

	return fee, nil
}
type Dish struct {
    Name        string
    PriceSantim int
    IsFasting   bool
	}
type Order struct {
    Items []Dish
    Area  string
    Paid  bool
	}

func markPaidCopy(o Order)  {  o.Paid = true }   // no effect
func markPaid(o *Order)     { o.Paid = true }   // works



type Greet interface{
	SayHello() string
}




type greet struct{
	name string
}



func(g greet) SayHello() string{
  return "Good Evening "+g.name
}





func GetGreeting(g Greet){
	fmt.Println(g.SayHello())
}
	*/