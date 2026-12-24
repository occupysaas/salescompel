package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"slices"
	"text/tabwriter"

	"salescompel/internal/oidc"
	"salescompel/internal/platform"
)

// authProviderCommand links organizations to OpenID Connect providers
// (docs/sign-in-providers.md).
func authProviderCommand(ctx context.Context, s *platform.Store, args []string, out io.Writer) error {
	if len(args) < 2 || !slices.Contains([]string{"set", "list", "check", "enable", "disable", "remove"}, args[1]) {
		return errors.New("usage: salescompel auth-provider set|list|check|enable|disable|remove")
	}
	p := platform.AuthProvider{}
	fs := flag.NewFlagSet("auth-provider", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&p.Tenant, "tenant", "", "organization")
	if args[1] != "list" {
		fs.StringVar(&p.Name, "name", "", "provider")
	}
	if args[1] == "set" {
		fs.StringVar(&p.Label, "label", "", "text on the button")
		fs.StringVar(&p.Issuer, "issuer", "", "issuer address")
		fs.StringVar(&p.ClientID, "client-id", "", "client ID")
		fs.StringVar(&p.Match, "match", "sub", "sub or email")
	}
	if e := fs.Parse(args[2:]); e != nil {
		return fmt.Errorf("auth-provider %s: %w", args[1], e)
	}
	if fs.NArg() != 0 {
		return errors.New("unexpected arguments")
	}
	if p.Tenant == "" || p.Name == "" && args[1] != "list" {
		return errors.New("--tenant and --name are required (list needs only --tenant)")
	}
	switch args[1] {
	case "set":
		if e := s.SetAuthProvider(ctx, p); e != nil {
			return e
		}
		_, e := fmt.Fprintf(out, "Register this callback address at the provider, after the server's public URL:\n  %s\nGive serve the client secret in this variable, then restart it:\n  %s\n",
			platform.AuthCallbackPath+p.Name, platform.SecretVariable(p.Name))
		return e
	case "enable", "disable":
		return s.EnableAuthProvider(ctx, p.Tenant, p.Name, args[1] == "enable")
	case "remove":
		return s.RemoveAuthProvider(ctx, p.Tenant, p.Name)
	}
	list, e := s.ListAuthProviders(ctx, p.Tenant)
	if e != nil {
		return e
	}
	if args[1] == "list" {
		w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "NAME\tACTIVE\tMATCH\tISSUER\tCLIENT ID\tLABEL")
		for _, v := range list {
			fmt.Fprintf(w, "%s\t%t\t%s\t%s\t%s\t%s\n", v.Name, v.Active, v.Match, v.Issuer, v.ClientID, v.Label)
		}
		return w.Flush()
	}
	i := slices.IndexFunc(list, func(v platform.AuthProvider) bool { return v.Name == p.Name })
	if i < 0 {
		return errors.New("the organization has no such provider")
	}
	if e = oidc.NewClient(nil).Check(ctx, oidc.Config{Issuer: list[i].Issuer}); e != nil {
		return e
	}
	_, e = fmt.Fprintln(out, "The provider answers and publishes its keys. Only a sign-in can test the client ID, the secret and the callback address.")
	return e
}

// authSecret reads a provider's client secret from the environment.
func authSecret(name string) string { return os.Getenv(platform.SecretVariable(name)) }

// logAuthProviders says at start-up which providers are on, and which lack
// their secret. A problem here stops neither the server nor passwords.
func logAuthProviders(ctx context.Context, s *platform.Store) {
	list, e := s.ActiveAuthProviders(ctx)
	if e != nil {
		log.Print("sign-in providers could not be read")
		return
	}
	for _, p := range list {
		if authSecret(p.Name) == "" {
			log.Printf("sign-in provider %s: off, %s is not set", p.Name, platform.SecretVariable(p.Name))
		} else {
			log.Printf("sign-in provider %s: on", p.Name)
		}
	}
}
