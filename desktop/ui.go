package main

import "context"

type launcherConfig struct {
	AppName     string
	Heading     string
	DBPath      string
	OpenLabel   string
	QuitLabel   string
	OpenBrowser func()
}

func waitForSignal(ctx context.Context) error {
	<-ctx.Done()
	return nil
}
