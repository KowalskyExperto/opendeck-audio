package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/kowalsky/opendeck-audio/internal/audio"
	"github.com/kowalsky/opendeck-audio/internal/icons"
	"github.com/kowalsky/opendeck-audio/internal/openaction"
	"github.com/kowalsky/opendeck-audio/internal/plugin"
	"github.com/kowalsky/opendeck-audio/internal/profilegen"
	"github.com/kowalsky/opendeck-audio/internal/slots"
)

func main() {
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)

	if len(os.Args) > 1 && os.Args[1] == "install-profile" {
		if err := runInstallProfile(os.Args[2:]); err != nil {
			log.Fatalf("[opendeck-audio] %v", err)
		}
		return
	}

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

func runInstallProfile(args []string) error {
	fs := flag.NewFlagSet("install-profile", flag.ExitOnError)
	profileName := fs.String("name", "Dynamic Audio XL", "Profile name to create in OpenDeck")
	backProfile := fs.String("back", "Default", "Target profile for the Switch Profile return key")
	layoutStr := fs.String("layout", string(profilegen.LayoutBack7), "Stream Deck XL layout: back7 (7 app cols + top-left return) or full8 (8 app cols)")
	deviceID := fs.String("device", "", "OpenDeck device directory ID (auto-detected if empty)")
	profilesDir := fs.String("profiles-dir", "", "OpenDeck profiles directory (auto-detected if empty)")

	if err := fs.Parse(args); err != nil {
		return err
	}

	dir := *profilesDir
	if dir == "" {
		var err error
		dir, err = profilegen.FindOpenDeckProfilesDir()
		if err != nil {
			return err
		}
	}

	layout := profilegen.Layout(*layoutStr)
	if layout != profilegen.LayoutBack7 && layout != profilegen.LayoutFull8 {
		return fmt.Errorf("invalid layout %q (use back7 or full8)", *layoutStr)
	}

	outPath, err := profilegen.InstallProfile(dir, *deviceID, *profileName, profilegen.Options{
		BackProfile: *backProfile,
		Layout:      layout,
	})
	if err != nil {
		return err
	}

	fmt.Printf("Installed OpenDeck profile (%s layout): %s\n", layout, outPath)
	fmt.Println("Restart OpenDeck to load the new profile.")
	return nil
}
