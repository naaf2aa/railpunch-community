//go:build !windows

package main

func shortPathName(string) string { return "" }

func hookAliasExe(string) string { return "" }
