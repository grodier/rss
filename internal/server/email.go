package server

import (
	"context"
	"errors"
	"net/http"

	"github.com/grodier/rss/internal/accounts"
	"github.com/grodier/rss/internal/mail"
	"github.com/grodier/rss/internal/rss"
)

// sendEmail renders the named email (internal/ui/emails) with data and
// queues it to to. Over the per-address cap it logs a warning and returns
// rss.ErrTooManyEmails, so a page can say the email wasn't sent.
func (s *Server) sendEmail(ctx context.Context, to, name string, data any) error {
	m, err := s.emails.Render(name, data)
	if err != nil {
		return err
	}
	m.To = to
	return s.queueEmail(ctx, name, m)
}

// queueEmail queues m, the email name. Over the per-address cap it logs a
// warning and returns rss.ErrTooManyEmails.
func (s *Server) queueEmail(ctx context.Context, name string, m mail.Message) error {
	err := s.services.EmailQueue.Enqueue(ctx, m)
	if errors.Is(err, rss.ErrTooManyEmails) {
		s.logger.WarnContext(ctx, "email not queued: too many emails to this address", "email", name)
	}
	return err
}

// logNoticeError logs err from queueing an email the page doesn't wait on,
// such as a security notice. The per-address cap isn't logged again:
// queueEmail has warned about it.
func (s *Server) logNoticeError(r *http.Request, err error) {
	if !errors.Is(err, rss.ErrTooManyEmails) {
		s.logError(r, err)
	}
}

// tooManyEmailsMessage says no link went to address, which has had too many
// emails in the last hour. An earlier link still works: a new one doesn't
// replace it.
func tooManyEmailsMessage(address string) string {
	return "We've sent several emails to " + address + " in the last hour, so we didn't send another. Check your inbox and spam folder for an earlier link, or try again in an hour."
}

// sendLink stores link's token and queues its email.
func (s *Server) sendLink(ctx context.Context, link accounts.Link) error {
	if err := s.services.TokenService.Create(ctx, link.Token); err != nil {
		return err
	}
	return s.queueEmail(ctx, link.Name, link.Email)
}

// absoluteURL returns path, which must start with "/", on the app's base URL,
// for links in emails and shared timelines' links.
func (s *Server) absoluteURL(path string) string {
	return s.config.BaseURL + path
}
