package jsonl

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/mlpnkp/p09-foundationdb/internal/domain"
)

func ReadAllFile(path string) ([]domain.Attempt, error) {
	return readFile(path, "journal", ReadAll)
}

func ReadFinalFile(path string) (domain.FinalState, error) {
	return readFile(path, "final state", ReadFinal)
}

func WriteFinalFile(path string, s domain.FinalState) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return fmt.Errorf("create final state next to %q: %w", path, err)
	}
	if err := errors.Join(WriteFinal(tmp, s), tmp.Close()); err != nil {
		return errors.Join(fmt.Errorf("write final state %q: %w", path, err), os.Remove(tmp.Name()))
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return errors.Join(fmt.Errorf("publish final state %q: %w", path, err), os.Remove(tmp.Name()))
	}
	return nil
}

func readFile[T any](path, what string, read func(io.Reader) (T, error)) (T, error) {
	var zero T
	file, err := os.Open(path) //nolint:gosec // the path is the command's argument
	if err != nil {
		return zero, fmt.Errorf("open %s %q: %w", what, path, err)
	}
	v, readErr := read(file)
	if err := errors.Join(readErr, file.Close()); err != nil {
		return zero, fmt.Errorf("read %s %q: %w", what, path, err)
	}
	return v, nil
}
