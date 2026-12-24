// Command hello is a small GoTaurus app that shows routing, groups,
// middleware, JSON input and errors.
//
// Run it from the repository root:
//
//	go run ./examples/hello
package main

import (
	"log"
	"net/http"

	"github.com/ibrarli/gotaurus"
	"github.com/ibrarli/gotaurus/middleware"
)

type CreateUser struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

func main() {
	app := gotaurus.New()

	// Global middleware: runs for every request.
	app.Use(middleware.Logger(), middleware.Recover())

	// GET /
	app.Get("/", func(c *gotaurus.Context) error {
		return c.JSON(http.StatusOK, gotaurus.Map{
			"message": "Hello from GoTaurus!",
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
			return err
		}
		if input.Name == "" {
			return gotaurus.Abort(http.StatusUnprocessableEntity, "The name field is required.")
		}
		return c.JSON(http.StatusCreated, input)
	})

	// GET /panic shows Recover at work: the server answers 500 and keeps running.
	app.Get("/panic", func(c *gotaurus.Context) error {
		panic("something went badly wrong")
	})

	if err := app.Run(":8080"); err != nil {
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
