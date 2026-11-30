// Package cli builds the m365 command tree.
//
// Two rules shape everything here: stdout carries the result and nothing
// else, and every failure leaves as exactly one line of JSON on stderr with a
// stable kind, so an agent can branch without parsing prose.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/wir-drei-digital/m365-cli/internal/api"
	"github.com/wir-drei-digital/m365-cli/internal/config"
	"github.com/wir-drei-digital/m365-cli/internal/i18n"
)

type app struct {
	res            *config.Resolved
	getenv         func(string) string
	stdout, stderr io.Writer
	stdin          io.Reader
	lang           string
	local          localAuth

	// Test seams; nil in production.
	httpClient *http.Client
	sleep      func(time.Duration)
	isTerminal func() bool
	now        func() time.Time
	// testNow is M365_TEST_NOW: the calendar clock, for tests only.
	testNow time.Time
}

// Execute is the process entry point. It returns the exit code: 0 success,
// 1 API or network error, 2 usage error or refusal.
func Execute(args []string) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// The first Ctrl-C cancels gracefully; restoring the default handling
	// right away lets a second one kill the process.
	go func() { <-ctx.Done(); stop() }()
	a := &app{getenv: os.Getenv, stdout: os.Stdout, stderr: os.Stderr, stdin: os.Stdin}
	a.sleep = contextSleeper(ctx)
	return a.runContext(ctx, args)
}

// contextSleeper returns a sleep that ends as soon as ctx is done, so Ctrl-C
// interrupts a retry wait.
func contextSleeper(ctx context.Context) func(time.Duration) {
	return func(d time.Duration) {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-ctx.Done():
		case <-t.C:
		}
	}
}

func (a *app) t(key string, args ...any) string { return i18n.T(a.lang, key, args...) }

func (a *app) runContext(ctx context.Context, args []string) int {
	a.lang = config.NormalizeLang(a.getenv("M365_LANG"))
	if a.getenv("M365_LANG") == "" {
		a.lang = config.NormalizeLang(a.getenv("LANG"))
	}
	res, err := config.Resolve(a.getenv, proxyOnlyBuild)
	if err != nil {
		return a.renderError(a.configErr(err))
	}
	a.res = res
	a.lang = res.Lang
	// M365_TEST_NOW fixes the date the calendar commands count from. It is
	// a test seam, honoured only with the test opt-in M365_ALLOW_CUSTOM_BASE=1.
	if v := strings.TrimSpace(a.getenv("M365_TEST_NOW")); v != "" && res.AllowCustomBase {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			return a.renderError(api.New(api.KindUsage, a.t("config.bad_test_now", v)))
		}
		a.testNow = t
	}
	if a.local == nil {
		a.local = newLocal(a)
	}

	root := a.newRoot()
	root.SetArgs(args)
	root.SetOut(a.stdout)
	root.SetErr(a.stderr)
	if err := root.ExecuteContext(ctx); err != nil {
		return a.renderError(err)
	}
	return 0
}

// configErr translates a config package error into a usage error.
func (a *app) configErr(err error) *api.Error {
	var ce *config.Err
	if errors.As(err, &ce) {
		return api.New(api.KindUsage, i18n.T(a.lang, ce.MsgKey, ce.Args...))
	}
	return api.New(api.KindUsage, err.Error())
}

// renderError writes err as one line of JSON on stderr and returns the exit
// code.
func (a *app) renderError(err error) int {
	var apiErr *api.Error
	if !errors.As(err, &apiErr) {
		// Anything not classified is a cobra parse failure: a usage error.
		apiErr = api.New(api.KindUsage, err.Error())
	}
	raw, mErr := marshal(apiErr)
	if mErr != nil {
		raw, _ = marshal(&api.Error{Kind: apiErr.Kind, Message: apiErr.Message, Status: apiErr.Status})
	}
	fmt.Fprintln(a.stderr, string(raw))
	return apiErr.ExitCode()
}
