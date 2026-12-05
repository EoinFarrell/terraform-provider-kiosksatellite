package main

import (
	"context"
	"flag"
	"log"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"

	"github.com/EoinFarrell/terraform-provider-kiosksatellite/internal/provider"
)

// Generate the registry docs from the schema and examples/.
//go:generate go run github.com/hashicorp/terraform-plugin-docs/cmd/tfplugindocs generate --provider-name kiosksatellite

// Set by GoReleaser.
var version = "dev"

func main() {
	var debug bool
	flag.BoolVar(&debug, "debug", false, "run the provider with support for debuggers like delve")
	flag.Parse()

	err := providerserver.Serve(context.Background(), provider.New(version), providerserver.ServeOpts{
		Address: "registry.terraform.io/eoinfarrell/kiosksatellite",
		Debug:   debug,
	})
	if err != nil {
		log.Fatal(err.Error())
	}
}
