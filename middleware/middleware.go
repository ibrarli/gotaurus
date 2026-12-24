// Package middleware holds the middleware that ships with GoTaurus.
//
// Add middleware to every request with App.Use, or to a group of routes
// with Router.Group:
//
//	app.Use(middleware.Logger(), middleware.Recover())
//
// Put Logger first so it also logs the 500 that Recover sends after a panic.
package middleware
