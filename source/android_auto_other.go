//go:build !windows && !android

package main

func (u *UI) autoCommand(string) bool { return false }
func autoReply(string, any, error)    {}
func autoRefreshLibrary()             {}
