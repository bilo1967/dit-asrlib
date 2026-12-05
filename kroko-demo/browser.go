//go:build !desktop

package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"
)

func main() {
	base := flag.String("base", ".", "directory contenente kroko-pro e la cache dei modelli")
	port := flag.Int("port", 8765, "porta HTTP locale")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	demo, err := startDemo(*base, *port)
	if err != nil {
		log.Fatal(err)
	}
	defer demo.close()
	log.Printf("Apri %s", demo.url)
	select {
	case <-ctx.Done():
	case err := <-demo.done:
		if err != nil {
			log.Print(err)
		}
	}
}
