package main

import (
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestVersion(t *testing.T) {
	output, err := execute(t, "version")

	require.NoError(t, err)
	require.NotEmpty(t, output)
}

func TestServeRejectsAMissingConfiguration(t *testing.T) {
	t.Setenv("DATABASE_URL", "")

	_, err := execute(t, "serve")

	require.ErrorIs(t, err, errMissingDatabaseURL)
}

func TestOpenDatabaseHidesThePassword(t *testing.T) {
	_, err := openDatabase(t.Context(), "postgres://user:s3cret@localhost:port/test")

	require.Error(t, err)
	require.NotContains(t, err.Error(), "s3cret")
}

func execute(t *testing.T, arguments ...string) (string, error) {
	t.Helper()
	var output strings.Builder
	root := newRootCommand()
	root.SetArgs(arguments)
	root.SetOut(&output)
	root.SetErr(io.Discard)
	err := root.ExecuteContext(t.Context())
	return output.String(), err
}
