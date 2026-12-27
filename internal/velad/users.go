package velad

import (
	"errors"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"go.xchunk.org/vela/internal/auth/adminclient"
)

func newUserCommand(env Env) *cobra.Command {
	root := &cobra.Command{Use: "user", Short: "Manage Vela Auth accounts through the local admin socket"}
	for _, operation := range []string{"create", "list", "info", "disable", "enable", "reset-password", "revoke-sessions"} {
		use := operation + " USERNAME"
		args := cobra.ExactArgs(1)
		if operation == "list" {
			use = operation
			args = cobra.NoArgs
		}
		root.AddCommand(&cobra.Command{
			Use: use, Args: args,
			RunE: func(cmd *cobra.Command, args []string) error {
				socket, _ := env.LookupEnv("VELA_AUTH_SOCKET")
				if socket == "" {
					return errors.New("VELA_AUTH_SOCKET is required")
				}
				var name string
				if len(args) > 0 {
					name = args[0]
				}
				result, err := adminclient.Admin(cmd.Context(), socket, operation, name)
				if err != nil {
					return fmt.Errorf("%s account: %w", operation, err)
				}
				if result.User != nil {
					result.Users = []adminclient.User{*result.User}
				}
				for _, user := range result.Users {
					status := "active"
					if user.TemporaryExpiresAt != nil {
						status = "pending"
					}
					if user.Disabled {
						status = "disabled"
					}
					if _, err = fmt.Fprintf(env.Stdout, "%s\t%s\t%s\n", user.ID, user.Username, status); err != nil {
						return fmt.Errorf("write account: %w", err)
					}
				}
				if result.TemporaryPassword != "" {
					if result.User == nil || result.User.TemporaryExpiresAt == nil {
						return errors.New("missing temporary credential expiry")
					}
					_, err = fmt.Fprintf(env.Stdout, "Temporary password: %s\nExpires: %s\nPassword change required at first login.\n", result.TemporaryPassword, result.User.TemporaryExpiresAt.Format(time.RFC3339))
					if err != nil {
						return fmt.Errorf("write temporary credential: %w", err)
					}
				}
				return nil
			},
		})
	}
	return root
}
