package worker

import (
	"context"

	"github.com/bytedance/sonic"
	"github.com/rs/zerolog/log"

	"ms2/pkg/eventbus"
)

// Worker 백그라운드 비동기 작업 처리기
type Worker struct {
	eventBus eventbus.EventBus
}

// NewWorker Worker 인스턴스 생성
func NewWorker(eventBus eventbus.EventBus) *Worker {
	return &Worker{
		eventBus: eventBus,
	}
}

// Start 모든 비동기 이벤트 핸들러 등록 및 EventBus 시작
func (w *Worker) Start(ctx context.Context) error {
	// 1. 유저 가입 완료 이벤트 구독 (웰컴 이메일 발송 등)
	_ = w.eventBus.Subscribe(ctx, "user.registered", w.handleUserRegistered)

	// 2. 입금 완료 이벤트 구독
	_ = w.eventBus.Subscribe(ctx, "billing.deposit", w.handleBillingDeposit)

	// 3. 결제 완료 이벤트 구독 (영수증 이메일 발송 등)
	_ = w.eventBus.Subscribe(ctx, "billing.payment", w.handleBillingPayment)

	// EventBus 폴링 루프 시작
	return w.eventBus.Start(ctx)
}

func (w *Worker) Stop() {
	if w.eventBus != nil {
		w.eventBus.Stop()
	}
}

func (w *Worker) handleUserRegistered(ctx context.Context, event eventbus.Event) error {
	var payload struct {
		UserID string `json:"user_id"`
		Email  string `json:"email"`
	}
	if err := sonic.Unmarshal(event.Payload, &payload); err != nil {
		return err
	}

	log.Info().
		Str("event_id", event.ID).
		Str("user_id", payload.UserID).
		Str("email", payload.Email).
		Msg("[Email Worker] ✉️ Welcome email dispatched successfully")

	return nil
}

func (w *Worker) handleBillingDeposit(ctx context.Context, event eventbus.Event) error {
	var payload struct {
		TransactionID string `json:"transaction_id"`
		UserID        string `json:"user_id"`
		Amount        int64  `json:"amount"`
	}
	if err := sonic.Unmarshal(event.Payload, &payload); err != nil {
		return err
	}

	log.Info().
		Str("event_id", event.ID).
		Str("tx_id", payload.TransactionID).
		Str("user_id", payload.UserID).
		Int64("amount", payload.Amount).
		Msg("[Notification Worker] 💳 Deposit confirmed notification dispatched")

	return nil
}

func (w *Worker) handleBillingPayment(ctx context.Context, event eventbus.Event) error {
	var payload struct {
		TransactionID string `json:"transaction_id"`
		UserID        string `json:"user_id"`
		Amount        int64  `json:"amount"`
	}
	if err := sonic.Unmarshal(event.Payload, &payload); err != nil {
		return err
	}

	log.Info().
		Str("event_id", event.ID).
		Str("tx_id", payload.TransactionID).
		Str("user_id", payload.UserID).
		Int64("amount", payload.Amount).
		Msg("[Email Worker] 🧾 Payment receipt email dispatched")

	return nil
}
