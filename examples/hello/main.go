// Command hello is a small GoTaurus app that shows configuration, routing,
// groups, middleware, JSON input, validation and errors.
//
// Run it with its own .env file:
//
//	cd examples/hello
//	cp .env.example .env
//	go run .
//
// Without a .env file it runs on the defaults in Config.
package main

import (
	"fmt"
	"log"
	"net/http"

	"github.com/ibrarli/gotaurus"
	"github.com/ibrarli/gotaurus/config"
	"github.com/ibrarli/gotaurus/middleware"
	"github.com/ibrarli/gotaurus/validate"
)

// Config holds the app's settings, read from the environment and .env.
type Config struct {
	Name  string `env:"APP_NAME" default:"GoTaurus Hello"`
	Env   string `env:"APP_ENV" default:"production"`
	Debug bool   `env:"APP_DEBUG" default:"false"`
	Port  int    `env:"APP_PORT" default:"8080"`
}

// CreateUser is the input for POST /api/users. c.Bind checks the rules in
// its validate tags and answers 422 with a message per field if any fail.
type CreateUser struct {
	Name  string `json:"name" validate:"required|min:2|max:100"`
	Email string `json:"email" validate:"required|email"`
	Role  string `json:"role" validate:"in:admin,editor,viewer"`
}

func main() {
	// Read .env into the environment, then the environment into Config.
	if err := config.LoadEnv(); err != nil {
		log.Fatal(err)
	}
	var cfg Config
	if err := config.Load(&cfg); err != nil {
		log.Fatal(err)
	}

	app := gotaurus.New()
	app.Debug = cfg.Debug // shows the real cause of errors: development only

	// Global middleware: runs for every request.
	app.Use(middleware.Logger(), middleware.Recover())

	// GET /
	app.Get("/", func(c *gotaurus.Context) error {
		return c.JSON(http.StatusOK, gotaurus.Map{
			"message": "Hello from " + cfg.Name + "!",
			"env":     cfg.Env,
			"version": gotaurus.Version,
		})
	})

	// GET /hello/Ada?greeting=Hi  →  "Hi, Ada!"
	app.Get("/hello/{name}", func(c *gotaurus.Context) error {
		greeting := c.QueryDefault("greeting", "Hello")
		return c.String(http.StatusOK, greeting+", "+c.Param("name")+"!")
	})

	// Every route in this group starts with /api and runs apiVersion first.
	api := app.Group("/api", apiVersion)

	// GET /api/users/1
	api.Get("/users/{id}", func(c *gotaurus.Context) error {
		if c.Param("id") != "1" {
			return gotaurus.Abort(http.StatusNotFound, "User not found.")
		}
		return c.JSON(http.StatusOK, gotaurus.Map{"id": 1, "name": "Ada Lovelace"})
	})

	// POST /api/users  with  {"name": "Grace", "email": "grace@example.com"}
	api.Post("/users", func(c *gotaurus.Context) error {
		var input CreateUser
		if err := c.Bind(&input); err != nil {
			return err // bad JSON is a 400; failed rules are a 422
		}
		if input.Email == "ada@example.com" {
			// Checks that need a database can't be tags. Return the same
			// error type and the client gets the same 422 shape.
			return validate.Errors{{Field: "email", Rule: "unique", Message: "The email has already been taken."}}
		}
		return c.JSON(http.StatusCreated, input)
	})

	// GET /panic shows Recover at work: the server answers 500 and keeps
	// running. With APP_DEBUG=true the response also shows the panic.
	app.Get("/panic", func(c *gotaurus.Context) error {
		panic("something went badly wrong")
	})

	if err := app.Run(fmt.Sprintf(":%d", cfg.Port)); err != nil {
		log.Fatal(err)
	}
}

// apiVersion is a middleware written as a plain function: it adds a header
// and then calls next to continue.
func apiVersion(next gotaurus.HandlerFunc) gotaurus.HandlerFunc {
	return func(c *gotaurus.Context) error {
		c.SetHeader("X-API-Version", "1")
		return next(c)
	}
}
