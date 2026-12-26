package main

import (
	"log"

	"github.com/egoist/mygo"
	"painless-new/internal/app"
)

func main() {
	mygo.App.WhenReady(func() {
		app.Open()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
