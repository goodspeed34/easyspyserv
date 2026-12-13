package main

import (
	"context"
	"easyspyserv/internal/server"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"
)

func main() {
	addr := flag.String("listen", "127.0.0.1:5555", "TCP listener")
	device := flag.String("device", "tone", "tone, rtl, rtl_tcp, hackrf, wav, extio or exec")
	file := flag.String("file", "", "stereo WAV or RF64 IQ recording")
	loop := flag.Bool("loop", false, "repeat recording continuously")
	dll := flag.String("dll", "", "trusted ExtIO DLL")
	host := flag.String("extio-host", "", "path to matching Windows ExtIO host")
	rate := flag.Uint64("rate", 2400000, "samples per second")
	freq := flag.Uint64("freq", 100000000, "center frequency in Hz")
	address := flag.String("upstream", "127.0.0.1:1234", "rtl_tcp address")
	signed := flag.Bool("signed", false, "exec driver emits signed bytes")
	side := flag.String("af-sideband", "usb", "SSB audio sideband (usb or lsb)")
	width := flag.Int64("af-bandwidth", 2700, "audio passband width in Hz above 300 Hz")
	audioRate := flag.Int64("af-rate", 48000, "mono audio samples per second")
	offset := flag.Int64("af-offset", 0, "signed carrier offset from receiver center in Hz")
	idle := flag.Duration("idle-timeout", 2*time.Minute, "command timeout while stopped (0 disables)")
	lifetime := flag.Duration("session-timeout", 0, "maximum session duration (0 disables)")
	fixed := flag.Bool("read-only", false, "lock hardware center even for one listener")
	clients := flag.Int("max-clients", 1, "connection limit (2-64 fixes the hardware center)")
	help := flag.Bool("help", false, "show usage")
	version := flag.Bool("version", false, "print version")
	list := flag.Bool("list-devices", false, "list compiled source types")
	for short, long := range map[string]string{"h": "help", "V": "version", "l": "listen", "d": "device", "r": "rate", "f": "freq", "u": "upstream"} {
		flag.Var(flag.Lookup(long).Value, short, "alias for --"+long)
	}
	usage := func() {
		fmt.Fprintln(flag.CommandLine.Output(), "Usage: easyspyserv [options] [-- PROGRAM [ARG ...]]")
		flag.PrintDefaults()
	}
	flag.Usage = usage
	flag.Parse()
	if *help {
		flag.CommandLine.SetOutput(os.Stdout)
		usage()
		return
	}
	if *version {
		fmt.Println("easyspyserv 0.1.0-dev (GPL-3.0-only)")
		return
	}
	if *list {
		fmt.Println("tone\nrtl\nrtl_tcp\nhackrf\nwav\nextio\nexec")
		return
	}
	if *idle < 0 || *lifetime < 0 {
		fmt.Fprintln(os.Stderr, "negative timeout")
		os.Exit(2)
	}
	if *clients < 1 || *clients > 64 {
		fmt.Fprintln(os.Stderr, "--max-clients must be 1 through 64")
		os.Exit(2)
	}
	if *device != "exec" && (flag.NArg() != 0 || *signed) {
		fmt.Fprintln(os.Stderr, "driver arguments and --signed require --device exec")
		os.Exit(2)
	}
	c := server.Config{IdleTimeout: *idle, SessionTimeout: *lifetime, Device: *device, Address: *address, Signed: *signed, Args: flag.Args(), Rate: uint32(*rate), Frequency: uint32(*freq)}
	if (*device != "wav" && (*file != "" || *loop)) || (*device != "extio" && (*dll != "" || *host != "")) {
		fmt.Fprintln(os.Stderr, "--file/--loop require wav and --dll/--extio-host require extio")
		os.Exit(2)
	}
	var err error
	switch *device {
	case "wav":
		explicitCenter, explicitRate := false, false
		flag.Visit(func(f *flag.Flag) {
			switch f.Name {
			case "freq", "f":
				explicitCenter = true
			case "rate", "r":
				explicitRate = true
			}
		})
		if *file == "" {
			err = fmt.Errorf("wav requires --file")
		} else {
			err = c.Recording(*file, *loop, explicitCenter)
		}
		if err == nil && explicitRate && *rate != uint64(c.Rate) {
			err = fmt.Errorf("recording rate is %d Hz", c.Rate)
		}
		*fixed = true
	case "extio":
		err = c.ExtIO(*dll, *host)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	lo, hi, e := c.Limits()
	if e != nil || *rate > 1<<32-1 || *freq < uint64(lo) || *freq > uint64(hi) {
		fmt.Fprintln(os.Stderr, "invalid device, rate, frequency or missing exec program")
		os.Exit(2)
	}
	var customAudio bool
	flag.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "af-sideband", "af-rate", "af-bandwidth", "af-offset":
			customAudio = true
		}
	})
	if customAudio {
		if err := c.AudioDefaults(*side, *width, *audioRate, *offset); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
	}
	l, e := net.Listen("tcp", *addr)
	if e != nil {
		log.Fatal(e)
	}
	log.Printf("%s %d Hz at %d samples/s, listening on %s", c.Device, c.Frequency, c.Rate, l.Addr())
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	context.AfterFunc(ctx, func() { l.Close() })
	var wg sync.WaitGroup
	defer wg.Wait()
	if *clients > 1 || *fixed {
		c = c.Shared(ctx)
		defer c.Wait()
	}
	slots := make(chan struct{}, *clients)
	for {
		conn, e := l.Accept()
		if e != nil {
			if ctx.Err() != nil {
				return
			}
			log.Fatal(e)
		}
		select {
		case slots <- struct{}{}:
		default:
			conn.Close()
			continue
		}
		wg.Add(1)
		go func(conn net.Conn) {
			defer wg.Done()
			defer func() { <-slots }()
			release := context.AfterFunc(ctx, func() { conn.Close() })
			defer release()
			if err := c.Serve(conn); err != nil {
				log.Print(err)
			}
		}(conn)
	}
}
