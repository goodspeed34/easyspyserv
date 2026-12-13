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
	rm -f bin/easyspyserv bin/easyspyserv-extio32.exe bin/easyspyserv-extio64.exe

.PHONY: extio
extio:
	mkdir -p bin
	i686-w64-mingw32-gcc -std=c11 -Wall -Wextra -Werror -O2 -municode -o bin/easyspyserv-extio32.exe extio/host.c
	x86_64-w64-mingw32-gcc -std=c11 -Wall -Wextra -Werror -O2 -municode -o bin/easyspyserv-extio64.exe extio/host.c
