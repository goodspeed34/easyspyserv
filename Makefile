PREFIX ?= /usr/local
BINDIR ?= $(PREFIX)/bin
MANDIR ?= $(PREFIX)/share/man
.PHONY: all test install uninstall clean
all:
	go build -trimpath -o bin/easyspyserv ./cmd/easyspyserv
test:
	go vet ./...
	go test ./...
install: all
	install -Dm755 bin/easyspyserv $(DESTDIR)$(BINDIR)/easyspyserv
	install -Dm644 man/easyspyserv.1 $(DESTDIR)$(MANDIR)/man1/easyspyserv.1
	install -Dm644 man/easyspyserv-driver.7 $(DESTDIR)$(MANDIR)/man7/easyspyserv-driver.7
uninstall:
	rm -f $(DESTDIR)$(BINDIR)/easyspyserv $(DESTDIR)$(MANDIR)/man1/easyspyserv.1 $(DESTDIR)$(MANDIR)/man7/easyspyserv-driver.7
clean:
	rm -f bin/easyspyserv
