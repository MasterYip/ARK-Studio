// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package main

// `ark-server model-accounts` (Go only, T-0586, D-0390): the server's own
// sign-ins as account entries, and accounts made personal, on an
// organization database directly, for runbooks run by whoever holds the
// server's files.  The running server reads the document on every request,
// so no restart is needed.  Writes go through the same code
// (modelaccounts.Data) and the same audit log as the settings page.
//
//	ark-server model-accounts --org-db PATH show
//	ark-server model-accounts --org-db PATH ensure-host [--harness H] [--force]
//	ark-server model-accounts --org-db PATH to-personal (--id ma_… | --host H) --owner USER
//
// ensure-host adds the entries of the server's own sign-ins (the server
// does it at start-up too) and drops the legacy server-wide defaults; --host
// names the host entry of a harness instead of an id.
//
// USER is a user id (usr_…) or a username.  --dry-run prints the result
// without saving; --actor names the admin recorded in the audit log.

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/user"
	"sort"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pyos"
	"arkstudio/go/internal/modelaccounts"
	"arkstudio/go/internal/org"
	"arkstudio/go/internal/server"
)

const modelAccountsUsage = `usage: ark-server model-accounts --org-db PATH [--actor NAME] [--dry-run] COMMAND
  show
  ensure-host [--harness H] [--force]
  to-personal (--id ma_... | --host H) --owner USER
USER is a user id (usr_...) or a username.`

func modelAccountsCommand(argv []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("model-accounts", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dbPath := fs.String("org-db", "", "the organization database (runtime/org.sqlite3)")
	actor := fs.String("actor", "", "the admin recorded in the audit log (username)")
	dry := fs.Bool("dry-run", false, "print the result without saving")
	if err := fs.Parse(argv); err != nil {
		return 2
	}
	rest := fs.Args()
	if *dbPath == "" || len(rest) == 0 {
		fmt.Fprintln(stderr, modelAccountsUsage)
		return 2
	}
	if _, err := os.Stat(*dbPath); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	mgr, err := org.Open(*dbPath, 1)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	defer mgr.Close()
	ctx := context.Background()
	store := &modelaccounts.Store{Opts: mgr}
	cmd, args := rest[0], rest[1:]
	sub := flag.NewFlagSet(cmd, flag.ContinueOnError)
	sub.SetOutput(stderr)
	harness := sub.String("harness", "", "agent harness (codex, claude, gemini, opencode, antigravity)")
	force := sub.Bool("force", false, "ensure-host: add an entry that was deleted before")
	host := sub.String("host", "", "to-personal: the host entry of this harness")
	owner := sub.String("owner", "", "user id or username")
	id := sub.String("id", "", "model account id")
	if err := sub.Parse(args); err != nil {
		return 2
	}
	var (
		action string
		detail = pyjson.NewObject("via", "ark-server model-accounts", "os_user", osUserName())
		change func(*modelaccounts.Data) error
	)
	switch cmd {
	case "show":
		d, err := store.Load(ctx)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		return printModelAccounts(stdout, ctx, mgr, d)
	case "ensure-host":
		var harnesses []string
		if h := strings.ToLower(strings.TrimSpace(*harness)); h != "" {
			if !modelaccounts.HostHarness(h) {
				fmt.Fprintf(stderr, "error: %s has no sign-in of the server's own\n", h)
				return 2
			}
			harnesses = []string{h}
		}
		home := pyos.Home()
		present := func(h string) bool { return modelaccounts.HostPresent(h, home, os.Getenv) }
		// Nothing to add or move: save nothing (no audit entry), so a runbook
		// can run it again.
		if d, err := store.Load(ctx); err == nil {
			if _, _, changed := d.EnsureHost(harnesses, home, present, *force); !changed {
				fmt.Fprintln(stdout, "unchanged: nothing to save")
				return printModelAccounts(stdout, ctx, mgr, d)
			}
		}
		action = "model_account.host_ensure"
		change = func(d *modelaccounts.Data) error {
			added, dropped, _ := d.EnsureHost(harnesses, home, present, *force)
			server.HostEnsureDetail(detail, added, dropped)
			return nil
		}
	case "to-personal":
		ownerID, err := cliUserRef(ctx, mgr, *owner)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 2
		}
		action = "model_account.to_personal"
		detail.Set("owner_user_id", ownerID)
		change = func(d *modelaccounts.Data) error {
			target := strings.TrimSpace(*id)
			if h := strings.ToLower(strings.TrimSpace(*host)); h != "" {
				a, ok := d.HostAccountOf(h)
				if !ok {
					return fmt.Errorf("there is no entry of the server's own %s sign-in (run ensure-host first)", h)
				}
				target = a.ID
			}
			detail.Set("account", target)
			a, err := d.ToPersonal(target, ownerID)
			if err == nil {
				detail.Set("label", a.Label).Set("harness", a.Harness).Set("method", a.Method).Set("config_dir", a.ConfigDir).Set("host", a.Host)
			}
			return err
		}
	default:
		fmt.Fprintln(stderr, modelAccountsUsage)
		return 2
	}
	if *dry {
		d, err := store.Load(ctx)
		if err == nil {
			err = change(&d)
		}
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		fmt.Fprintln(stdout, "dry run: nothing saved; the result would be:")
		return printModelAccounts(stdout, ctx, mgr, d)
	}
	d, err := store.Update(ctx, strings.TrimSpace(*actor), action, detail, change)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "saved (%s)\n", action)
	return printModelAccounts(stdout, ctx, mgr, d)
}

// cliUserRef maps a user id or username to a user id.
func cliUserRef(ctx context.Context, mgr *org.Manager, ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", fmt.Errorf("--owner is required")
	}
	if _, ok, err := mgr.UserByID(ctx, ref); err != nil {
		return "", err
	} else if ok {
		return ref, nil
	}
	id, err := mgr.UserIDFor(ctx, ref)
	if err != nil {
		return "", err
	}
	if id == "" {
		return "", fmt.Errorf("there is no user %q", ref)
	}
	return id, nil
}

func osUserName() string {
	if u, err := user.Current(); err == nil {
		return u.Username
	}
	return ""
}

// printModelAccounts prints the non-secret part of the stored document.
func printModelAccounts(w io.Writer, ctx context.Context, mgr *org.Manager, d modelaccounts.Data) int {
	name := func(id string) string {
		if id == "" {
			return ""
		}
		if row, ok, err := mgr.UserByID(ctx, id); err == nil && ok {
			return row.Str("username")
		}
		return "?"
	}
	type acct struct {
		ID, Label, Harness, Method, Scope string
		Owner                             string `json:",omitempty"`
		OwnerName                         string `json:",omitempty"`
		ConfigDir                         string `json:",omitempty"`
		KeyEnv                            string `json:",omitempty"`
		Host                              bool   `json:",omitempty"`
		AllMembers                        bool
		Members                           []string `json:",omitempty"`
	}
	out := struct {
		Accounts         []acct
		HostSeeded       []string          `json:",omitempty"`
		ServerDefaults   map[string]string `json:",omitempty"`
		ProjectDefaults  map[string]map[string]string
		PersonalDefaults map[string]map[string]string
		Switching        map[string]modelaccounts.SwitchPolicy
	}{HostSeeded: d.HostSeeded, ServerDefaults: d.ServerDefaults, ProjectDefaults: d.Defaults,
		PersonalDefaults: d.PersonalDefaults, Switching: d.Switching}
	for _, a := range d.Accounts {
		out.Accounts = append(out.Accounts, acct{ID: a.ID, Label: a.Label, Harness: a.Harness, Method: a.Method,
			Scope: a.EffectiveScope(), Owner: a.OwnerUserID, OwnerName: name(a.OwnerUserID), ConfigDir: a.ConfigDir, KeyEnv: a.KeyEnv,
			Host: a.Host, AllMembers: a.AllMembers, Members: a.Members})
	}
	sort.SliceStable(out.Accounts, func(i, j int) bool { return out.Accounts[i].Harness < out.Accounts[j].Harness })
	b, _ := json.MarshalIndent(out, "", "  ")
	fmt.Fprintln(w, string(b))
	return 0
}
