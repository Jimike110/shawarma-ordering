package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"shawarma/internal/app"
	"strings"
	"time"
)

func main() {
	mode := flag.String("mode", "bootstrap", "bootstrap, recovery, provider or provider-recovery")
	username := flag.String("username", "", "account login")
	name := flag.String("name", "", "owner display name")
	flag.Parse()
	if *mode == "import" {
		log.Fatal("Personal staff import is retired. Create shared store logins through the owner Access workspace.")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	store, e := app.Open(ctx, os.Getenv("DATABASE_URL"))
	if e != nil {
		log.Fatal(e)
	}
	defer store.DB.Close()
	switch *mode {
	case "bootstrap", "recovery", "provider", "provider-recovery":
		raw, e := io.ReadAll(io.LimitReader(os.Stdin, 1025))
		if e != nil {
			log.Fatal(e)
		}
		password := strings.TrimRight(string(raw), "\r\n")
		if *mode == "provider" || *mode == "provider-recovery" {
			e = store.ProvisionProvider(ctx, *username, *name, password, *mode == "provider-recovery")
		} else if *mode == "bootstrap" {
			e = store.BootstrapOwner(ctx, *username, *name, password)
		} else {
			e = store.RecoverOwner(ctx, *username, password)
		}
		if e != nil {
			log.Fatal(e)
		}
	default:
		log.Fatal("Unknown mode")
	}
	fmt.Println("Account operation completed. No passwords are logged.")
}
