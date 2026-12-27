// Command openapi prints the OpenAPI description of the API.
package main

import (
	"fmt"
	"os"

	"github.com/aafeher/gopura/internal/api"
)

func main() {
	description, err := api.Description()
	if err == nil {
		_, err = os.Stdout.Write(description)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "openapi:", err)
		os.Exit(1)
	}
}
