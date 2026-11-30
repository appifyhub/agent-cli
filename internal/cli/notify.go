package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/appifyhub/agent-cli/internal/api"
	"github.com/appifyhub/agent-cli/internal/config"
	"github.com/appifyhub/agent-cli/internal/credentials"
	"github.com/appifyhub/agent-cli/internal/session"
	"github.com/appifyhub/agent-cli/internal/term"
)

func (s *rootState) notifyCommand() *cobra.Command {
	cat, name := s.deps.Text, s.deps.Build.Name
	var chat, platform string
	var paths []string
	command := withHelp(&cobra.Command{
		Use: "notify [<message>]", Short: cat.T("command.notify.short"), Long: cat.T("command.notify.long"),
		Args: func(cmd *cobra.Command, args []string) error {
			_, err := notifyTarget(chat, platform, cmd.Flags().Changed("chat"), cmd.Flags().Changed("platform"), s.deps.Getenv, config.File{}, cat)
			if err != nil {
				return s.failure(err)
			}
			if len(args) > 1 {
				return usageError(cat.T("notify.single_argument"))
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			message, err := s.notifyMessage(args, len(paths) != 0)
			if err != nil {
				return err
			}
			for _, path := range paths {
				file, err := openNotifyAttachment(path)
				if err != nil {
					return usageError(cat.T("notify.invalid_attachment", "path", strconv.Quote(path)))
				}
				_ = file.Close()
			}
			return s.runNotify(cmd.Context(), message, chat, platform, cmd.Flags().Changed("chat"), cmd.Flags().Changed("platform"), paths)
		},
	}, cat.T("command.notify.examples", "name", name), cat.T("command.notify.environment"), cat.T("command.notify.exit_codes"))
	command.Flags().StringArrayVar(&paths, "attach", nil, cat.T("command.notify.flag_attach"))
	_ = command.MarkFlagFilename("attach")
	command.Flags().StringVar(&chat, "chat", "", cat.T("command.notify.flag_chat"))
	command.Flags().StringVar(&platform, "platform", "", cat.T("command.notify.flag_platform"))
	_ = command.RegisterFlagCompletionFunc("platform", func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
		return []string{"telegram", "whatsapp"}, cobra.ShellCompDirectiveNoFileComp
	})
	return command
}

func (s *rootState) runNotify(ctx context.Context, message, chat, platform string, chatSet, platformSet bool, paths []string) error {
	d := s.deps
	home, err := config.ResolveHome(d.Getenv, d.UserHomeDir, d.Build.Name)
	if err != nil {
		return s.failure(err)
	}
	file, err := config.Load(config.Path(home))
	if err != nil {
		return s.failure(err)
	}
	target, err := notifyTarget(chat, platform, chatSet, platformSet, d.Getenv, file, d.Text)
	if err != nil {
		return s.failure(err)
	}
	auth := session.Session{Credentials: credentials.Env{
		Getenv: d.Getenv, Term: d.Term, Keychain: d.Keychain, Service: d.Build.Name,
		Home: home, WorkFactor: d.ScryptWorkFactor,
		Prompts: credentials.Prompts{Passphrase: d.Text.T("connect.passphrase")},
	}}
	var delivery api.Delivery
	err = auth.Call(ctx, func(identity session.Identity) error {
		apiURL, urlErr := config.APIURL(d.Getenv, file, d.Build.APIURL)
		if urlErr != nil {
			return urlErr
		}
		if urlErr := config.ValidateAPIURL(apiURL); urlErr != nil {
			return urlErr
		}
		client := s.newClient(apiURL)
		var callErr error
		if len(paths) != 0 {
			batch := api.AttachmentBatch{Paths: paths, Open: openNotifyAttachment}
			if target.ChatID != "" {
				delivery, callErr = client.NotifyChatWithAttachments(ctx, identity.Token, target.ChatID, message, batch)
			} else {
				delivery, callErr = client.NotifyUserWithAttachments(ctx, identity.Token, identity.UserID, message, target.Platform, batch)
			}
			if api.IsKind(callErr, api.KindUnreachable) || errors.Is(callErr, context.Canceled) || errors.Is(callErr, context.DeadlineExceeded) {
				_, _ = fmt.Fprintln(d.Stderr, d.styled(term.Err, term.Warning, d.Text.T("notify.attachment_unknown")))
			}
			var backend *api.Error
			if errors.As(callErr, &backend) && backend.Kind == api.KindServerFault && backend.Code == api.CodeNotificationUndelivered && backend.Message != "" {
				return &Failure{Code: ExitFailure, Message: backend.Message}
			}
		} else if target.ChatID != "" {
			delivery, callErr = client.NotifyChat(ctx, identity.Token, target.ChatID, message)
		} else {
			delivery, callErr = client.NotifyUser(ctx, identity.Token, identity.UserID, message, target.Platform)
		}
		return callErr
	})
	if err != nil {
		return s.failure(err)
	}
	if s.verbose {
		line := d.Text.T("notify.sent")
		if chat := delivery.Chat; chat != nil {
			platform := term.Clean(chat.Platform, 0)
			switch platform {
			case "telegram":
				platform = d.Text.T("notify.telegram")
			case "whatsapp":
				platform = d.Text.T("notify.whatsapp")
			}
			title := term.Clean(chat.Title, 0)
			if title == "" {
				title = d.Text.T("chats.untitled")
			}
			kind := d.Text.T("status.group")
			if chat.Private {
				kind = d.Text.T("status.private")
			}
			line = d.Text.T("notify.sent_to", "platform", platform, "title", title, "kind", kind)
		}
		if _, err := fmt.Fprintln(d.Stdout, d.styled(term.Out, term.Success, line)); err != nil {
			return err
		}
	}
	s.warnLowCredit(delivery.CreditBalance)
	return nil
}

func openNotifyAttachment(path string) (io.ReadCloser, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fs.ErrInvalid
	}
	file, err := os.OpenFile(path, os.O_RDONLY|notifyOpenFlags, 0)
	if err != nil {
		return nil, err
	}
	info, err = file.Stat()
	if err == nil && info.Mode().IsRegular() {
		return file, nil
	}
	_ = file.Close()
	if err != nil {
		return nil, err
	}
	return nil, fs.ErrInvalid
}
