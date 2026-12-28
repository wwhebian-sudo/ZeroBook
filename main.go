package main

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"
)

func main() {
	ensureSampleBook()
	cfg := loadConfig()

	fe, err := NewFontEngine()
	if err != nil {
		fmt.Fprintf(os.Stderr, "ZeroBook font error: %v\n", err)
		os.Exit(1)
	}

	fb, err := OpenFramebuffer()
	if err != nil {
		fmt.Fprintf(os.Stderr, "ZeroBook framebuffer error: %v\n", err)
		os.Exit(1)
	}
	defer fb.Close()

	inp, err := OpenInput()
	if err != nil {
		fmt.Fprintf(os.Stderr, "ZeroBook input error: %v\n", err)
		os.Exit(1)
	}
	defer inp.Close()

	app := NewApp(fb, fe, inp, cfg)

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		app.quit = true
	}()

	app.Run()
}
