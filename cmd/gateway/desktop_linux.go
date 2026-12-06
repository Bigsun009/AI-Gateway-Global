package main

import "errors"

func desktopSupported() bool  { return false }
func desktopRun(string) error { return errors.New("Windows only") }
func desktopError(error)      {}
func attachConsole()          {}

func guiChild(string) error { return errors.New("Windows GUI only") }
