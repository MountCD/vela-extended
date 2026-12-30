package velad

import (
	"bytes"
	"errors"
	"fmt"
	"text/tabwriter"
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
					return userCommandError(name, err)
				}
				return writeUserResult(env, operation, result)
			},
		})
	}
	return root
}

func userCommandError(name string, err error) error {
	var failure *adminclient.Error
	if !errors.As(err, &failure) {
		return err
	}
	switch failure.Code {
	case "invalid_username":
		return fmt.Errorf("invalid account name %q", name)
	case "unknown_user":
		return fmt.Errorf("no account named %q", name)
	case "username_taken":
		return fmt.Errorf("account name %q is already taken", name)
	case "invalid_request":
		return errors.New("invalid account request")
	default:
		return errors.New("internal error from Vela Auth")
	}
}

func userDate(value *time.Time) string {
	if value == nil {
		return "—"
	}
	return value.UTC().Format("2006-01-02 15:04 UTC")
}

func writeUserResult(env Env, operation string, result adminclient.AdminResult) error {
	if result.Issuer == "" || (operation == "list" && result.Users == nil) {
		return errors.New("incomplete Vela Auth response")
	}
	var output bytes.Buffer
	table := tabwriter.NewWriter(&output, 0, 0, 2, ' ', 0)
	if operation == "list" {
		_, _ = fmt.Fprintln(table, "ID\tUSERNAME\tSTATUS\tLAST SIGN-IN")
		for _, u := range result.Users {
			_, _ = fmt.Fprintf(table, "%s\t%s\t%s\t%s\n", u.ID, u.Username, u.Status, userDate(u.LastLoginAt))
		}
	} else {
		user := result.User
		if user == nil || user.ID == "" {
			return errors.New("missing account in Vela Auth response")
		}
		messages := map[string]string{"create": "User created", "info": "User details", "disable": "User disabled", "enable": "User enabled", "reset-password": "Password reset", "revoke-sessions": "Sessions revoked"}
		_, _ = fmt.Fprintf(&output, "%s\n\n", messages[operation])
		_, _ = fmt.Fprintf(table, "Username\t%s\nUser ID\t%s\n", user.Username, user.ID)
		if operation == "create" || operation == "reset-password" {
			if result.TemporaryPassword == "" || user.TemporaryExpiresAt == nil {
				return errors.New("missing temporary credential in Vela Auth response")
			}
			_, _ = fmt.Fprintf(table, "Temporary password\t%s\nExpires\t%s\nPassword change\trequired at first sign-in\n", result.TemporaryPassword, userDate(user.TemporaryExpiresAt))
		} else {
			_, _ = fmt.Fprintf(table, "Status\t%s\nLast sign-in\t%s\nSessions\t%d\n", user.Status, userDate(user.LastLoginAt), user.Sessions)
		}
	}
	if err := table.Flush(); err != nil {
		return err
	}
	_, err := output.WriteTo(env.Stdout)
	return err
}
