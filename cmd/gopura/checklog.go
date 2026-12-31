package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/aafeher/gopura/internal/audit"
	"github.com/aafeher/gopura/internal/config"
	"github.com/aafeher/gopura/internal/store"
)

// known is what the operator knows from elsewhere, so that the database cannot lie about it.
type known struct {
	// earlier are the public keys of this installation before its key was replaced.
	earlier []ed25519.PublicKey
	// kept are hashes by position, from lines of the log of the portal.
	kept map[int64][]byte
	// anyKey accepts signatures of unknown keys too, as the portal does every hour.
	anyKey bool
}

func parseKnown(args []string) (known, error) {
	k := known{kept: map[int64][]byte{}}
	flags := flag.NewFlagSet("check-log", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.Func("earlier-key", "", func(value string) error {
		key, err := audit.ParsePublicKey(value)
		k.earlier = append(k.earlier, key)
		return err
	})
	flags.Func("kept", "", func(value string) error {
		position, digits, _ := strings.Cut(value, ":")
		at, err := strconv.ParseInt(position, 10, 64)
		hash, wrong := hex.DecodeString(digits)
		if err != nil || wrong != nil || at < 1 || len(hash) != sha256.Size {
			return errors.New("it is a position, a colon and a hash")
		}
		k.kept[at] = hash
		return nil
	})
	flags.BoolVar(&k.anyKey, "any-key", false, "")
	if err := flags.Parse(args); err != nil {
		return known{}, err
	}
	if flags.NArg() > 0 {
		return known{}, fmt.Errorf("unknown argument %q", flags.Arg(0))
	}
	return k, nil
}

// checkLog goes through the whole log from the beginning, and says what it has found.
func checkLog(ctx context.Context, cfg config.CheckLog, k known, stdout io.Writer) error {
	signer, err := audit.NewSigner(cfg.Key.Reveal())
	if err != nil {
		return err
	}
	db, err := store.Open(ctx, cfg.Database)
	if err != nil {
		return err
	}
	defer db.Close()
	var last audit.Checkpoint
	foreign, seen := 0, 0
	end, err := db.CheckLog(ctx, func(c audit.Checkpoint) error {
		own, err := signer.Check(c, k.earlier...)
		if own {
			last = c
		} else {
			foreign++
		}
		return err
	}, func(end audit.End) error {
		hash, ok := k.kept[end.Position]
		if !ok {
			return nil
		}
		seen++
		if !bytes.Equal(hash, end.Hash) {
			return fmt.Errorf("%w: the entry is not the one that was kept at position %d", audit.ErrBroken, end.Position)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if seen < len(k.kept) {
		return fmt.Errorf("%w: it ends at position %d, before one that was kept", audit.ErrBroken, end.Position)
	}
	if foreign > 0 && !k.anyKey {
		return fmt.Errorf("%d signatures come from another key. If the key of the installation was replaced, give the earlier public key with --earlier-key. "+
			"Otherwise somebody has changed the log", foreign)
	}
	_, _ = fmt.Fprintf(stdout, "The log is intact. Number of entries: %d\n", end.Position)
	if last.Position > 0 {
		_, _ = fmt.Fprintf(stdout, "Signed up to position %d on %s, hash %s\n", last.Position, last.At.UTC().Format(time.RFC3339), hex.EncodeToString(last.Hash))
	} else {
		_, _ = fmt.Fprintln(stdout, "Nothing in it is signed.")
	}
	_, _ = fmt.Fprintf(stdout, "Public key: %s\n", signer.PublicKey())
	return nil
}
