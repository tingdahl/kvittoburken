package main

import "context"

type missingDBAction int

const (
	missingDBActionQuit missingDBAction = iota
	missingDBActionLocate
	missingDBActionCreateDefault
)

type launcherConfig struct {
	AppName      string
	Heading      string
	DBPath       string
	OpenLabel    string
	MoveLabel    string
	SwitchLabel  string
	QuitLabel    string
	OpenBrowser  func()
	MoveDatabase func(destPath string) (string, error)
	OpenDatabase func(targetPath string) (string, error)
}

func waitForSignal(ctx context.Context) error {
	<-ctx.Done()
	return nil
}
