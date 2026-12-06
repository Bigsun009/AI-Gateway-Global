package devkit

import (
	"aigateway/internal/durable"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const locationFile = "devkit-location.txt"
const LocationLimit = 32768

// Location returns the selected DevKit directory, or the expected default
// directory along with the reason discovery failed.
func Location() (string, error) {
	gatewayDir, err := Root()
	if err != nil {
		return "", err
	}
	return resolveLocation(gatewayDir)
}

func resolveLocation(gatewayDir string) (string, error) {
	root, err := locationRoot(gatewayDir)
	if err == nil {
		err = validateLocation(root)
	}
	return root, err
}

// locationRoot also resolves a directory whose executable or manifest is broken.
func locationRoot(gatewayDir string) (string, error) {
	data, err := read(filepath.Join(gatewayDir, locationFile), LocationLimit+1)
	if os.IsNotExist(err) {
		parent := filepath.Dir(gatewayDir)
		root, err := locatePluginRoot(parent)
		if root == "" {
			root = filepath.Join(parent, "DevKit")
		}
		return root, err
	}
	if err != nil {
		return "", fmt.Errorf("настройка каталога DevKit: %w", err)
	}
	return cleanLocation(strings.TrimSuffix(string(data), "\n"))
}

func cleanLocation(path string) (string, error) {
	if len(path) > LocationLimit || !utf8.ValidString(path) || strings.ContainsAny(path, "\x00\r\n") || !filepath.IsAbs(path) {
		return "", fmt.Errorf("укажите абсолютный путь к папке DevKit")
	}
	return filepath.Clean(path), nil
}

// SetLocation changes the owner-selected directory for both MCP and AGP.
func SetLocation(path string) error {
	gatewayDir, err := Root()
	if err != nil {
		return err
	}
	return saveLocation(gatewayDir, path)
}

func saveLocation(gatewayDir, path string) error {
	path, err := selectedLocation(path)
	if err != nil {
		return err
	}
	return persistLocation(gatewayDir, path)
}

func selectedLocation(path string) (string, error) {
	path, err := cleanLocation(path)
	if err != nil {
		return "", err
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	path, err = cleanLocation(path)
	if err != nil {
		return "", err
	}
	return path, validateLocation(path)
}

func persistLocation(gatewayDir, path string) error {
	tmp, err := os.CreateTemp(gatewayDir, "devkit-location-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.WriteString(path + "\n")
	if err == nil {
		err = tmp.Sync()
	}
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err := durable.ReplaceFile(tmp.Name(), filepath.Join(gatewayDir, locationFile)); err != nil {
		return err
	}
	return durable.SyncDir(gatewayDir)
}
