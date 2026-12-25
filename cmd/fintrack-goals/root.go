package main

import (
	"fmt"

	"github.com/spf13/cobra"
)

const configFlag = "config"

// newRootCommand builds the program with every subcommand attached.
func newRootCommand() *cobra.Command {
	root := &cobra.Command{
		Use:           "fintrack-goals",
		Short:         "Financial goals and category budgets.",
		SilenceUsage:  true,
		SilenceErrors: true, // main prints the error once
	}
	root.PersistentFlags().String(configFlag, "", "optional configuration file")
	root.AddCommand(
		newServeCommand(),
		newMigrateCommand(),
		newVersionCommand(),
	)
	return root
}

func loadConfig(command *cobra.Command) (*config, error) {
	path, err := command.Flags().GetString(configFlag)
	if err != nil {
		return nil, fmt.Errorf("read --%s: %w", configFlag, err)
	}
	settings, err := readConfig(path)
	if err != nil {
		return nil, fmt.Errorf("load configuration: %w", err)
	}
	return settings, nil
}
