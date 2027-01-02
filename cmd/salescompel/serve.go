package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"

	"salescompel/internal/callout"
	"salescompel/internal/credkeys"
	"salescompel/internal/mail"
	"salescompel/internal/mail/bounce"
	"salescompel/internal/mail/pop3"
	"salescompel/internal/oidc"
	"salescompel/internal/platform"
	"salescompel/internal/ratelimit"
)

type serveFlags struct {
	addr, publicURL, assets, cert, key string
	accessTTL                          time.Duration
	bulkWorkers, schedulerWorkers      int
	mailWorkers, outboundWorkers       int
	authRate, authBurst                int
	authLimiter                        *ratelimit.Limiter // nil when authRate is 0
	trustedProxies                     []netip.Prefix
	userRate, userBurst                int
	userLimiter                        *ratelimit.Limiter // nil when userRate is 0
}

// maxThrottle bounds the throttle flags, so that every accepted pair is one
// that ratelimit.New takes.
const maxThrottle = 1_000_000

// throttleKeys is how many clients a throttle remembers at once.
const throttleKeys = 100_000

// throttleClock is the clock of the throttles; a test stops it.
var throttleClock = time.Now

// newThrottle builds the limiter of one --<name>-rate and --<name>-burst
// pair; per is the time the rate counts in.
func newThrottle(name string, rate, burst int, per time.Duration) (*ratelimit.Limiter, error) {
	if rate < 0 || rate > maxThrottle {
		return nil, fmt.Errorf("%s-rate must be between 0 and %d", name, maxThrottle)
	}
	if burst < 1 || burst > maxThrottle {
		return nil, fmt.Errorf("%s-burst must be between 1 and %d", name, maxThrottle)
	}
	if rate == 0 {
		return nil, nil
	}
	return ratelimit.New(float64(rate)/per.Seconds(), burst, throttleKeys, throttleClock), nil
}

// options is what the flags say about the HTTP handler.
func (f serveFlags) options(publicURL string) platform.Options {
	return platform.Options{PublicURL: publicURL, AccessTokenTTL: f.accessTTL, AuthLimiter: f.authLimiter, TrustedProxies: f.trustedProxies, UserLimiter: f.userLimiter}
}

// emailFromEnv builds the outbound mail sender from the environment and the
// one start-up line that says whether email is on. The line never holds the
// URL, user, host, password or envelope sender.
func emailFromEnv(getenv func(string) string) (mail.Sender, string, error) {
	sender, err := mail.FromEnv(getenv)
	if err != nil {
		return nil, "", err
	}
	if !sender.Enabled() {
		return sender, "email: off", nil
	}
	return sender, "email: on (SMTP)", nil
}

// bouncesFromEnv reads the bounce settings. mailbox is nil without them.
func bouncesFromEnv(getenv func(string) string, sender mail.Sender) (base bounce.Base, mailbox *pop3.Server, err error) {
	if base, mailbox, err = bounce.FromEnv(getenv); err == nil && mailbox != nil && !sender.Enabled() {
		return bounce.Base{}, nil, errors.New("the SALESCOMPEL_BOUNCE_ settings need email: SALESCOMPEL_SMTP_URL is not set")
	}
	return base, mailbox, err
}

func parseTrustedProxy(v string) (netip.Prefix, error) {
	p, err := netip.ParsePrefix(v)
	if err != nil || p.Addr().Is4In6() || p.Bits() == 0 {
		return netip.Prefix{}, errors.New("must be a CIDR that holds only your proxies, such as 10.0.0.5/32")
	}
	return p.Masked(), nil
}

// proxyHint is the start-up line for a server that looks as if it runs
// behind a proxy nobody named: every client then shares one throttle bucket.
func (f serveFlags) proxyHint(publicURL string) string {
	u, err := url.Parse(publicURL)
	if err != nil || f.authLimiter == nil || len(f.trustedProxies) > 0 || loopbackHost(u.Hostname()) {
		return ""
	}
	if host, _, err := net.SplitHostPort(f.addr); err != nil || !loopbackHost(host) {
		return ""
	}
	return "listening on loopback for a public URL without --trusted-proxy: all clients behind the proxy share one sign-in throttle (--auth-rate)"
}

func loopbackHost(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || ip != nil && ip.IsLoopback()
}

// bulkWorkersHelp documents the workers' connection budget.
const bulkWorkersHelp = "Bulk API workers run inside serve; 0 disables them. They use their own records database pool " +
	"(DATABASE_URL) of 2 connections per worker plus 2, separate from the pool requests use"

func parseServeFlags(args []string) (serveFlags, error) {
	var f serveFlags
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.StringVar(&f.addr, "addr", "127.0.0.1:8080", "listen address")
	fs.StringVar(&f.publicURL, "public-url", "", "public OAuth origin")
	fs.DurationVar(&f.accessTTL, "access-token-ttl", 2*time.Hour, "OAuth access token lifetime")
	fs.StringVar(&f.assets, "assets", "web/dist", "built web assets; empty disables UI")
	fs.StringVar(&f.cert, "tls-cert", "", "TLS certificate")
	fs.StringVar(&f.key, "tls-key", "", "TLS private key")
	fs.IntVar(&f.bulkWorkers, "bulk-workers", 2, bulkWorkersHelp)
	fs.IntVar(&f.schedulerWorkers, "scheduler-workers", 1, "Scheduled flow workers run inside serve; 0 disables them. They use their own records database pool (DATABASE_URL) and identity database pool (AUTH_DATABASE_URL), each with at least one connection per worker")
	fs.IntVar(&f.mailWorkers, "mail-workers", 1, "Workers that send the email flows queue run inside serve; 0 disables them, and they don't start when email is off. They use their own records database pool (DATABASE_URL) with at least one connection per worker. A message is sent at once, with up to four retries after 1, 5, 15 and 40 minutes")
	fs.IntVar(&f.outboundWorkers, "outbound-workers", 2, "Workers that send the queued outbound messages run inside serve; 0 disables them. They use their own records database pool (DATABASE_URL) with at least one connection per worker. A message is sent until its endpoint acknowledges it, for up to 24 hours")
	fs.IntVar(&f.authRate, "auth-rate", 300, "sign-in and token requests per minute for one client address; 0 turns the throttle off")
	fs.IntVar(&f.authBurst, "auth-burst", 100, "sign-in and token requests one client address may send at once")
	fs.IntVar(&f.userRate, "user-rate", 50, "API requests per second for one user; 0 turns the throttle off")
	fs.IntVar(&f.userBurst, "user-burst", 100, "API requests one user may send at once")
	fs.Func("trusted-proxy", "CIDR of your reverse proxy, whose X-Forwarded-For then names the client; it must hold no clients (repeatable). Without it, clients behind a proxy share one throttle", func(v string) error {
		p, e := parseTrustedProxy(v)
		if e == nil {
			f.trustedProxies = append(f.trustedProxies, p)
		}
		return e
	})
	if e := fs.Parse(args); e != nil {
		return f, e
	}
	var e error
	if f.authLimiter, e = newThrottle("auth", f.authRate, f.authBurst, time.Minute); e != nil {
		return f, e
	}
	if f.userLimiter, e = newThrottle("user", f.userRate, f.userBurst, time.Second); e != nil {
		return f, e
	}
	if f.schedulerWorkers < 0 {
		return f, errors.New("scheduler-workers must not be negative")
	}
	if f.mailWorkers < 0 {
		return f, errors.New("mail-workers must not be negative")
	}
	if f.outboundWorkers < 0 {
		return f, errors.New("outbound-workers must not be negative")
	}
	if f.bulkWorkers < 0 {
		return f, errors.New("bulk-workers must not be negative")
	}
	return f, nil
}

// flowWorker is what serve gives a worker store that runs flows.
type flowWorker interface {
	SetCredentialKeys(*credkeys.Ring)
	SetCalloutClient(*callout.Client)
	SetMailer(mail.Sender)
}

// equipFlowWorker gives ws the process's credential keys, its one callout
// client and its mailer, so that the worker's callouts read secrets as the
// requests' do and share their in-flight limit (D105-11, D105-12).
func equipFlowWorker(ws flowWorker, keys *credkeys.Ring, client *callout.Client, mailer mail.Sender) {
	ws.SetCredentialKeys(keys)
	ws.SetCalloutClient(client)
	ws.SetMailer(mailer)
}

// openSchedulerWorker opens the scheduler workers' store on the records and
// identity logins and equips it as equipFlowWorker does.
func openSchedulerWorker(ctx context.Context, n int, keys *credkeys.Ring, client *callout.Client, mailer mail.Sender) (*platform.Store, error) {
	ws, err := platform.OpenSchedulerWorker(ctx, os.Getenv("DATABASE_URL"), os.Getenv("AUTH_DATABASE_URL"), n)
	if err != nil {
		return nil, err
	}
	equipFlowWorker(ws, keys, client, mailer)
	return ws, nil
}

// serve runs HTTP requests and each kind of worker on separate pools.
func serve(s *platform.Store, args []string, out io.Writer) (serveErr error) {
	f, err := parseServeFlags(args)
	if err != nil {
		return err
	}
	if (f.cert == "") != (f.key == "") {
		return errors.New("both TLS certificate and key required")
	}
	host, _, err := net.SplitHostPort(f.addr)
	if err != nil {
		return errors.New("invalid listen address")
	}
	ip := net.ParseIP(host)
	if f.cert == "" && host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return errors.New("non-loopback listeners require TLS")
	}
	resolvedURL, err := platform.ResolvePublicURL(f.publicURL, f.addr, f.cert != "")
	if err != nil {
		return err
	}
	if f.accessTTL <= 0 {
		return errors.New("access-token-ttl must be positive")
	}
	if err = platform.AssetDir(f.assets); err != nil {
		return err
	}
	mailer, emailLine, err := emailFromEnv(os.Getenv)
	if err != nil {
		return err
	}
	bounces, mailbox, err := bouncesFromEnv(os.Getenv, mailer)
	if err != nil {
		return err
	}
	// A malformed key list or callout allowlist stops the start; each error
	// names its variable, never the value (Plan 104).
	keys, err := credkeys.FromEnv()
	if err != nil {
		return err
	}
	// One client for the whole process, so its in-flight limit counts the
	// requests' callouts, the scheduler workers' and the outbound messages
	// together (D105-12, D98-01).
	client, err := callout.NewClient(os.LookupEnv)
	if err != nil {
		return err
	}
	s.SetCredentialKeys(keys)
	s.SetCalloutClient(client)
	done, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err = s.BackfillSearch(done, out); err != nil {
		return err
	}
	opts := f.options(resolvedURL)
	s.SetMailer(mailer)
	opts.Mailer = mailer
	s.SetBounceBase(bounces)
	opts.BounceMailbox = mailbox != nil
	opts.OIDC = oidc.NewClient(nil)
	opts.AuthSecret = authSecret
	logAuthProviders(done, s)
	server := &http.Server{Addr: f.addr, Handler: platform.NewHandlerWithOptions(s, f.assets, opts), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 1 << 16}
	// Join every started pool, including when opening the next pool fails.
	workers, stopWorkers := context.WithCancel(done)

	pool := make(chan error, 5)
	var workerCount int
	defer func() {
		stopWorkers()
		for range workerCount {
			serveErr = errors.Join(serveErr, <-pool)
		}
	}()
	if f.bulkWorkers > 0 {
		ws, err := platform.OpenBulkWorker(done, os.Getenv("DATABASE_URL"), f.bulkWorkers)
		if err != nil {
			return err
		}
		ws.SetMailer(mailer)
		workerCount++
		go func() {
			err := ws.RunBulkWorkers(workers, f.bulkWorkers)
			ws.Close()
			pool <- err
		}()
	}
	if f.schedulerWorkers > 0 {
		ws, err := openSchedulerWorker(done, f.schedulerWorkers, keys, client, mailer)
		if err != nil {
			return err
		}
		workerCount++
		go func() {
			err := ws.RunSchedulerWorkers(workers, f.schedulerWorkers)
			ws.Close()
			pool <- err
		}()
	}
	if f.mailWorkers > 0 && mailer.Enabled() {
		ws, err := platform.OpenMailWorker(done, os.Getenv("DATABASE_URL"), f.mailWorkers, mailer)
		if err != nil {
			return err
		}
		// List mail is tracked like direct mail (D80-09).
		ws.SetBounceBase(bounces)
		workerCount++
		go func() {
			err := ws.RunMailWorkers(workers, f.mailWorkers)
			ws.Close()
			pool <- err
		}()
	}
	if f.outboundWorkers > 0 {
		ws, err := platform.OpenOutboundWorker(done, os.Getenv("DATABASE_URL"), f.outboundWorkers, client)
		if err != nil {
			return err
		}
		workerCount++
		go func() {
			err := ws.RunOutboundWorkers(workers, f.outboundWorkers, resolvedURL)
			ws.Close()
			pool <- err
		}()
	}
	if mailbox != nil {
		ws, err := platform.OpenBounceWorker(done, os.Getenv("DATABASE_URL"))
		if err != nil {
			return err
		}
		workerCount++
		go func() {
			err := ws.RunBouncePoller(workers, bounces, mailbox)
			ws.Close()
			if errors.Is(err, context.Canceled) {
				err = nil
			}
			pool <- err
		}()
	}
	errCh := make(chan error, 1)
	go func() {
		if f.cert != "" {
			errCh <- server.ListenAndServeTLS(f.cert, f.key)
		} else {
			errCh <- server.ListenAndServe()
		}
	}()
	log.Printf("SalesCompel candidate listening on %s", f.addr)
	log.Print(emailLine)
	if mailbox != nil {
		log.Print("bounce mailbox: on")
	}
	if hint := f.proxyHint(resolvedURL); hint != "" {
		log.Print(hint)
	}
	select {
	case err = <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
	case <-done.Done():
		shutdownCtx, c := context.WithTimeout(context.Background(), 10*time.Second)
		defer c()
		err = server.Shutdown(shutdownCtx)
	}
	return err
}
