package app

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"cairn/internal/jobs"
	"cairn/internal/secrets"
	"cairn/internal/skills"
	"cairn/internal/store"
)

// Demo fills a new folder with an invented home business. No AI is used.
func Demo(home, files, version string) error {
	for name, text := range map[string]string{
		"Invoices/2026-11 Lotus Bakery.txt": "Invoice 118\nTo: Lotus Bakery\nAmount: 4,200\nDue: 15 December 2026\nState: paid\n",
		"Invoices/2026-12 Kavi Studio.txt":  "Invoice 119\nTo: Kavi Studio\nAmount: 9,750\nDue: 10 January 2027\nState: open\n",
		"Invoices/2026-12 Lotus Bakery.txt": "Invoice 120\nTo: Lotus Bakery\nAmount: 4,200\nDue: 15 January 2027\nState: open\n",
		"Customers.csv":                     "name,city,since\nLotus Bakery,Pune,2024\nKavi Studio,Chennai,2025\n",
		"Ideas for the shop.txt":            "- Gift boxes for festivals\n- A small workshop on Saturdays\n",
	} {
		p := filepath.Join(files, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	settings := "version: 1\nmodels:\n  practice:\n    type: practice\n    model: practice\nuse:\n  tasks: practice\nchannels:\n  web:\n    listen: 127.0.0.1:8788\n"
	if err := os.WriteFile(filepath.Join(home, "cairn.yaml"), []byte(settings), 0o600); err != nil {
		return err
	}
	a, err := Open(Options{Settings: home, Data: home, Version: version, Keys: &secrets.Memory{}, Trial: true})
	if err != nil {
		return err
	}
	defer a.Close()
	ctx, me := context.Background(), a.Owner.ID
	if err := a.Store.AddFolder(ctx, me, files, true); err != nil {
		return err
	}
	for _, f := range []string{"The shop is closed on Mondays.", "Lotus Bakery likes invoices on the first of the month."} {
		if err := a.Store.SaveMemory(ctx, me, &store.Memory{Fact: f, State: "accepted", Origin: "owner"}, 0, 0); err != nil {
			return err
		}
	}
	ready := skills.Ready()
	for i := range ready {
		if n := ready[i].Name; n == "weekly-review" || n == "meeting-notes" {
			ready[i].Person, ready[i].State, ready[i].Origin = me, "on", "owner"
			if err := a.Store.SaveSkill(ctx, me, &ready[i].Skill, 0, 0); err != nil {
				return err
			}
		}
	}
	if err := a.Store.SaveSkill(ctx, me, &store.Skill{Person: me, Name: "payment-reminder", About: "Writes a friendly reminder for a late payment. Use when somebody has not paid in time.", Body: "1. Thank them for the work together.\n2. Say the amount, the number of the bill and since when it is open.\n3. Ask for a date.\n4. Keep it under 100 words.", Use: "auto", Everyone: true, State: "suggested", Origin: "helper", Needs: []string{}}, 0, 0); err != nil {
		return err
	}
	if err := a.Store.SaveMemory(ctx, me, &store.Memory{Fact: "Kavi Studio usually pays late.", State: "suggested", Origin: "helper"}, 0, 0); err != nil {
		return err
	}
	helper := store.Agent{Person: me, Name: "Mira", About: "Looks after invoices and customers", Soul: "Exact and friendly. Likes tidy numbers.", Work: "Check amounts twice. Say which file every number comes from.", Abilities: []string{"file.*", "memory.*"}}
	if err := a.Store.SaveAgent(ctx, me, &helper); err != nil {
		return err
	}
	j := store.Job{Person: me, Agent: helper.ID, Name: "Open invoices", Ask: "List the open invoices.", Rule: "0 9 * * 1-5", IfMissed: "skip"}
	next, err := jobs.Next(j.Rule, time.Now(), time.Local)
	if err != nil {
		return err
	}
	j.NextRun = next.UnixMilli()
	return a.Store.SaveJob(ctx, &j)
}
