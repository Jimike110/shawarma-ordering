package main

import (
	"context"
	"flag"
	"log"
	"os"
	"shawarma/internal/app"
	"time"
)

func main() {
	store := flag.Int64("store", 0, "Store whose existing source identities should be matched")
	path := flag.String("file", "", "Reviewed manifest JSON path")
	mode := flag.String("mode", "full", "full, prices, ingredients, or poster (replace the live menu)")
	apply := flag.Bool("apply", false, "Commit; default is preview with rollback")
	flag.Parse()
	if *path == "" || *store < 1 {
		log.Fatal("Supply -store and -file. Preview is the default.")
	}
	raw, e := os.ReadFile(*path)
	if e != nil {
		log.Fatal("Cannot read reviewed manifest")
	}
	if len(raw) > 2*1024*1024 {
		log.Fatal("Manifest too large")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	s, e := app.Open(ctx, os.Getenv("DATABASE_URL"))
	if e != nil {
		log.Fatal("Cannot open target database; check DATABASE_URL")
	}
	defer s.DB.Close()
	var count int
	if *mode == "poster" {
		count, e = s.ReplaceBusinessMenu(ctx, raw, *store, *apply)
	} else {
		count, e = s.ImportBusinessMenu(ctx, raw, *store, *mode, *apply)
	}
	if e != nil {
		log.Fatal(e)
	}
	log.Printf("Reviewed dishes: %d; applied: %t (preview rolls back all changes)", count, *apply)
}
