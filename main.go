package main

import (
	laravel "go.laravel.com"

	"dispatcher/bootstrap"
)

func main() {
	laravel.Run(bootstrap.Options())
}
