//go:build !exclude_smtp

package main

import (
	_ "github.com/tingdahl/goutils/email/smtp"
)
