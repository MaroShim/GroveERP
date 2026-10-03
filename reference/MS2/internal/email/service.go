package email

import (
	"context"
	"fmt"
	"net/smtp"

	authv1 "ms2/internal/gen/proto/auth/v1"
	eventsv1 "ms2/internal/gen/proto/events/v1"
	"ms2/internal/lib/bootstrap" // Import bootstrap for config
	"ms2/pkg/events"
	"ms2/infrastructure/observability"

	"google.golang.org/protobuf/proto"
)

// Service defines the email worker service interface.
type Service interface {
	Start(ctx context.Context) error
}

type EmailService struct {
	bus events.EventBus
	cfg bootstrap.GlobalConfig
}

func NewService(bus events.EventBus, cfg bootstrap.GlobalConfig) *EmailService {
	return &EmailService{bus: bus, cfg: cfg}
}

// Start subscribes to the billing topic and processes events.
// It runs in the background until ctx is cancelled.
func (s *EmailService) Start(ctx context.Context) error {
	observability.Info().Msg("Email Service started")

	// Subscribe runs in a blocking loop, so we wrap it in a goroutine if we want Start to be non-blocking,
	// OR we assume Start is the main blocking entry point for a worker.
	// For consistency with typical "Service.Start" that might spawn background workers, let's spawn a goroutine here
	// but mostly the caller might expect it.
	// However, EventBus.Subscribe IS blocking.

	// Launch each subscription in its own goroutine to avoid blocking
	go func() {
		err := s.bus.Subscribe(ctx, events.TopicBilling, "email-workers", "worker-1", s.handleBillingEvent)
		if err != nil {
			observability.Error().Err(err).Msg("Email Service (Billing) subscription failed")
		}
	}()

	go func() {
		err := s.bus.Subscribe(ctx, events.TopicUserRegistered, "email-workers", "worker-1", s.handleUserRegisteredEvent)
		if err != nil {
			observability.Error().Err(err).Msg("Email Service (Auth) subscription failed")
		}
	}()
	go func() {
		err := s.bus.Subscribe(ctx, events.TopicEmailVerificationRequired, "email-workers", "worker-1", s.handleEmailVerificationRequired)
		if err != nil {
			observability.Error().Err(err).Msg("Email Service (Verification) subscription failed")
		}
	}()

	go func() {
		err := s.bus.Subscribe(ctx, events.TopicPasswordResetRequested, "email-workers", "worker-1", s.handlePasswordResetRequested)
		if err != nil {
			observability.Error().Err(err).Msg("Email Service (Reset) subscription failed")
		}
	}()

	return nil
}

func (s *EmailService) handleBillingEvent(ctx context.Context, payload []byte) error {
	var event eventsv1.PaymentSucceeded
	if err := proto.Unmarshal(payload, &event); err != nil {
		return fmt.Errorf("failed to unmarshal event: %w", err)
	}

	// Simulate Email Sending
	observability.Info().
		Str("type", "EMAIL_SEND").
		Str("request_id", event.RequestId).
		Float64("amount", event.Amount).
		Msgf("📧 Sending Payment Confirmation Email for ReqID: %s", event.RequestId)

	// Send Email
	subject := fmt.Sprintf("Payment Confirmation: %s", event.RequestId)
	body := fmt.Sprintf("Thank you for your payment of %.2f. Reqeust ID: %s", event.Amount, event.RequestId)

	// We don't have user email here, defaulting for demo/log
	to := "user@example.com"
	if err := s.sendEmail(to, subject, body); err != nil {
		observability.Error().Err(err).Msg("Failed to send Payment Email")
	} else {
		observability.Info().Str("email", to).Msg("📧 Sent Payment Email via SMTP")
	}

	return nil
}

func (s *EmailService) handleUserRegisteredEvent(ctx context.Context, payload []byte) error {
	var event authv1.UserRegistered
	if err := proto.Unmarshal(payload, &event); err != nil {
		return fmt.Errorf("failed to unmarshal user event: %w", err)
	}

	subject := "Welcome to F1 Service!"
	body := fmt.Sprintf("Hello %s,\n\nWelcome to our service. We are glad to have you.", event.Name)

	if err := s.sendEmail(event.Email, subject, body); err != nil {
		observability.Error().Err(err).Msg("Failed to send Welcome Email")
	} else {
		observability.Info().Str("email", event.Email).Msg("📧 Sent Welcome Email via SMTP")
	}

	return nil
}

func (s *EmailService) handleEmailVerificationRequired(ctx context.Context, payload []byte) error {
	var event authv1.EmailVerificationRequired
	if err := proto.Unmarshal(payload, &event); err != nil {
		return fmt.Errorf("failed to unmarshal verification event: %w", err)
	}

	subject := "Verify your email"
	link := fmt.Sprintf("http://localhost:3000/auth/verify-email?token=%s", event.Token)
	body := fmt.Sprintf("Please verify your email by clicking: %s", link)

	if err := s.sendEmail(event.Email, subject, body); err != nil {
		observability.Error().Err(err).Msg("Failed to send Verification Email")
	} else {
		observability.Info().Str("email", event.Email).Msg("📧 Sent Verification Email via SMTP")
	}

	return nil
}

func (s *EmailService) handlePasswordResetRequested(ctx context.Context, payload []byte) error {
	var event authv1.PasswordResetRequested
	if err := proto.Unmarshal(payload, &event); err != nil {
		return fmt.Errorf("failed to unmarshal reset event: %w", err)
	}

	subject := "Password Reset Request"
	link := fmt.Sprintf("http://localhost:3000/auth/reset-password?token=%s", event.Token)
	body := fmt.Sprintf("Reset your password here: %s\n\nIf you did not request this, ignore this email.", link)

	if err := s.sendEmail(event.Email, subject, body); err != nil {
		observability.Error().Err(err).Msg("Failed to send Reset Email")
	} else {
		observability.Info().Str("email", event.Email).Msg("📧 Sent Reset Email via SMTP")
	}

	return nil
}

func (s *EmailService) sendEmail(to, subject, body string) error {
	addr := fmt.Sprintf("%s:%s", s.cfg.SMTPHost, s.cfg.SMTPPort)
	// Simple email headers
	msg := []byte(fmt.Sprintf("To: %s\r\nSubject: %s\r\nFrom: %s\r\n\r\n%s\r\n", to, subject, s.cfg.SMTPFrom, body))

	var auth smtp.Auth
	if s.cfg.SMTPUser != "" {
		auth = smtp.PlainAuth("", s.cfg.SMTPUser, s.cfg.SMTPPass, s.cfg.SMTPHost)
	}

	observability.Info().Str("addr", addr).Str("to", to).Msg("Attempting SMTP send...")
	// Note: smtp.SendMail requires SSL/TLS usually if not localhost. For dev (Mailhog), no auth/tls is fine.
	err := smtp.SendMail(addr, auth, s.cfg.SMTPFrom, []string{to}, msg)
	if err != nil {
		return fmt.Errorf("smtp error: %w", err)
	}
	return nil
}


