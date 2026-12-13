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
	device := flag.String("device", "tone", "tone, rtl, rtl_tcp, hackrf or exec")
	rate := flag.Uint64("rate", 2400000, "samples per second")
	freq := flag.Uint64("freq", 100000000, "center frequency in Hz")
	address := flag.String("upstream", "127.0.0.1:1234", "rtl_tcp address")
	signed := flag.Bool("signed", false, "exec driver emits signed bytes")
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
		fmt.Println("tone\nrtl\nrtl_tcp\nhackrf\nexec")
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
	lo, hi, e := c.Limits()
	if e != nil || *rate > 1<<32-1 || *freq < uint64(lo) || *freq > uint64(hi) {
		fmt.Fprintln(os.Stderr, "invalid device, rate, frequency or missing exec program")
		os.Exit(2)
	}
	l, e := net.Listen("tcp", *addr)
	if e != nil {
		log.Fatal(e)
	}
	log.Print("listening on ", l.Addr())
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
