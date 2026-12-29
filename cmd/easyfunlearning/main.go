package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
	_ "time/tzdata" // a minimal image has no timezone database

	"github.com/f1code/easyfunlearning/internal/password"
	"github.com/f1code/easyfunlearning/internal/settings"
	"github.com/f1code/easyfunlearning/internal/store"
	"github.com/f1code/easyfunlearning/internal/web"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "hash-password" {
		if err := hashPassword(os.Stdin, os.Stdout); err != nil {
			log.Fatal(err)
		}
		return
	}
	cfg, err := settings.FromEnv(os.Getenv)
	if err != nil {
		log.Fatal(err)
	}
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("starting on :%s", cfg.Port)
	log.Fatal(http.ListenAndServe(":"+cfg.Port, web.New(cfg, st, time.Now)))
}

// hashPassword reads one line and prints the value for EFL_ADMIN_HASH.
func hashPassword(in io.Reader, out io.Writer) error {
	line, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && err != io.EOF {
		return err
	}
	pw := strings.TrimRight(line, "\r\n")
	if pw == "" {
		return errors.New("no password on standard input")
	}
	hash, err := password.New(pw)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, hash)
	return err
}
