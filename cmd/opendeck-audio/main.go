package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/kowalsky/opendeck-audio/internal/audio"
	"github.com/kowalsky/opendeck-audio/internal/icons"
	"github.com/kowalsky/opendeck-audio/internal/openaction"
	"github.com/kowalsky/opendeck-audio/internal/plugin"
	"github.com/kowalsky/opendeck-audio/internal/slots"
)

func main() {
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)

	args, err := openaction.ParseArgs(os.Args[1:])
	if err != nil {
		log.Fatalf("[opendeck-audio] %v", err)
	}

	client, err := openaction.Connect(args)
	if err != nil {
		log.Fatalf("[opendeck-audio] %v", err)
	}
	defer client.Close()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	backend := audio.NewPactlBackend()
	slotMgr := slots.NewManager(slots.DefaultGlobalConfig(), nil)
	iconResolver := icons.NewResolver()
	rt := plugin.New(client, backend, slotMgr, iconResolver)

	if err := rt.Run(ctx); err != nil {
		log.Printf("[opendeck-audio] runtime exited with error: %v", err)
		os.Exit(1)
	}
}
