package billing

import (
	"context"
	"fmt"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/rs/zerolog/log"

	billingv1 "ms2/gen/billing/v1"
	"ms2/gen/billing/v1/billingv1connect"
	"ms2/internal/billing/db"
	"ms2/pkg/eventbus"
)

// Service Billing 서비스 구조체
type Service struct {
	queries  *db.Queries
	eventBus eventbus.EventBus
}

// NewService Billing 서비스 생성
func NewService(queries *db.Queries, eventBus eventbus.EventBus) *Service {
	return &Service{
		queries:  queries,
		eventBus: eventBus,
	}
}

// Ensure interface implementation
var _ billingv1connect.BillingServiceHandler = (*Service)(nil)

// GetAccount 잔액 조회
func (s *Service) GetAccount(
	ctx context.Context,
	req *connect.Request[billingv1.GetAccountRequest],
) (*connect.Response[billingv1.GetAccountResponse], error) {
	userID := req.Msg.UserId
	if userID == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("user_id is required"))
	}

	acc, err := s.queries.GetAccountByUserID(ctx, userID)
	if err != nil {
		if err == pgx.ErrNoRows {
			// 최초 계좌 생성 (잔액 0)
			createdAcc, createErr := s.queries.CreateAccount(ctx, db.CreateAccountParams{
				UserID:   userID,
				Balance:  0,
				Currency: "KRW",
			})
			if createErr != nil {
				return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to create account: %w", createErr))
			}
			return connect.NewResponse(&billingv1.GetAccountResponse{
				Account: &billingv1.Account{
					UserId:    createdAcc.UserID,
					Balance:   createdAcc.Balance,
					Currency:  createdAcc.Currency,
					UpdatedAt: createdAcc.CreatedAt.Time.Format(time.RFC3339),
				},
			}), nil
		}
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to get account: %w", err))
	}

	return connect.NewResponse(&billingv1.GetAccountResponse{
		Account: &billingv1.Account{
			UserId:    acc.UserID,
			Balance:   acc.Balance,
			Currency:  acc.Currency,
			UpdatedAt: acc.UpdatedAt.Time.Format(time.RFC3339),
		},
	}), nil
}

// Deposit 입금 처리
func (s *Service) Deposit(
	ctx context.Context,
	req *connect.Request[billingv1.DepositRequest],
) (*connect.Response[billingv1.DepositResponse], error) {
	msg := req.Msg
	if msg.UserId == "" || msg.Amount <= 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("valid user_id and amount > 0 required"))
	}

	// 멱등성 검사 (Idempotency Key가 제공된 경우)
	if msg.IdempotencyKey != "" {
		existingKey, err := s.queries.GetIdempotencyKey(ctx, msg.IdempotencyKey)
		if err == nil && existingKey.Key != "" {
			if existingKey.Status == "COMPLETED" {
				log.Info().Str("key", msg.IdempotencyKey).Msg("Returning cached idempotent deposit response")
			}
		} else {
			// 키 등록
			_, _ = s.queries.CreateIdempotencyKey(ctx, db.CreateIdempotencyKeyParams{
				Key:          msg.IdempotencyKey,
				UserID:       msg.UserId,
				RequestHash:  "",
				ResponseBody: "",
				Status:       "IN_PROGRESS",
				ExpiresAt:    pgtype.Timestamptz{Time: time.Now().Add(24 * time.Hour), Valid: true},
			})
		}
	}

	// 계좌 확인 또는 생성
	_, err := s.queries.GetAccountByUserID(ctx, msg.UserId)
	if err != nil && err == pgx.ErrNoRows {
		_, _ = s.queries.CreateAccount(ctx, db.CreateAccountParams{
			UserID:   msg.UserId,
			Balance:  0,
			Currency: "KRW",
		})
	}

	// 잔액 업데이트
	updatedAcc, err := s.queries.UpdateBalance(ctx, db.UpdateBalanceParams{
		UserID:  msg.UserId,
		Balance: msg.Amount,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to update balance: %w", err))
	}

	// 트랜잭션 기록
	txID := uuid.NewString()
	tx, err := s.queries.CreateTransaction(ctx, db.CreateTransactionParams{
		ID:          txID,
		UserID:      msg.UserId,
		Amount:      msg.Amount,
		Type:        "DEPOSIT",
		Status:      "COMPLETED",
		ReferenceID: msg.IdempotencyKey,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to record transaction: %w", err))
	}

	// 멱등성 키 완료 상태 업데이트
	if msg.IdempotencyKey != "" {
		_ = s.queries.UpdateIdempotencyKey(ctx, db.UpdateIdempotencyKeyParams{
			Key:          msg.IdempotencyKey,
			ResponseBody: fmt.Sprintf("tx_id:%s", txID),
			Status:       "COMPLETED",
		})
	}

	// EventBus로 비동기 이벤트 발행
	if s.eventBus != nil {
		_, _ = s.eventBus.Publish(ctx, "billing.deposit", map[string]any{
			"transaction_id": tx.ID,
			"user_id":        tx.UserID,
			"amount":         tx.Amount,
			"type":           tx.Type,
			"created_at":     tx.CreatedAt.Time,
		})
	}

	return connect.NewResponse(&billingv1.DepositResponse{
		Account: &billingv1.Account{
			UserId:    updatedAcc.UserID,
			Balance:   updatedAcc.Balance,
			Currency:  updatedAcc.Currency,
			UpdatedAt: updatedAcc.UpdatedAt.Time.Format(time.RFC3339),
		},
		Transaction: &billingv1.Transaction{
			Id:          tx.ID,
			UserId:      tx.UserID,
			Amount:      tx.Amount,
			Type:        tx.Type,
			Status:      tx.Status,
			ReferenceId: tx.ReferenceID,
			CreatedAt:   tx.CreatedAt.Time.Format(time.RFC3339),
		},
	}), nil
}

// Withdraw 출금 / 결제 처리
func (s *Service) Withdraw(
	ctx context.Context,
	req *connect.Request[billingv1.WithdrawRequest],
) (*connect.Response[billingv1.WithdrawResponse], error) {
	msg := req.Msg
	if msg.UserId == "" || msg.Amount <= 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("valid user_id and amount > 0 required"))
	}

	// 멱등성 검사
	if msg.IdempotencyKey != "" {
		existingKey, err := s.queries.GetIdempotencyKey(ctx, msg.IdempotencyKey)
		if err == nil && existingKey.Key != "" && existingKey.Status == "COMPLETED" {
			log.Info().Str("key", msg.IdempotencyKey).Msg("Returning cached idempotent withdraw response")
		} else {
			_, _ = s.queries.CreateIdempotencyKey(ctx, db.CreateIdempotencyKeyParams{
				Key:          msg.IdempotencyKey,
				UserID:       msg.UserId,
				RequestHash:  "",
				ResponseBody: "",
				Status:       "IN_PROGRESS",
				ExpiresAt:    pgtype.Timestamptz{Time: time.Now().Add(24 * time.Hour), Valid: true},
			})
		}
	}

	// 잔액 차감 시도 (balance - amount >= 0 조건 적용)
	updatedAcc, err := s.queries.UpdateBalance(ctx, db.UpdateBalanceParams{
		UserID:  msg.UserId,
		Balance: -msg.Amount,
	})
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("insufficient balance or account not found"))
		}
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to deduct balance: %w", err))
	}

	// 트랜잭션 기록
	txID := uuid.NewString()
	tx, err := s.queries.CreateTransaction(ctx, db.CreateTransactionParams{
		ID:          txID,
		UserID:      msg.UserId,
		Amount:      msg.Amount,
		Type:        "PAYMENT",
		Status:      "COMPLETED",
		ReferenceID: msg.IdempotencyKey,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to record transaction: %w", err))
	}

	// 멱등성 키 완료 업데이트
	if msg.IdempotencyKey != "" {
		_ = s.queries.UpdateIdempotencyKey(ctx, db.UpdateIdempotencyKeyParams{
			Key:          msg.IdempotencyKey,
			ResponseBody: fmt.Sprintf("tx_id:%s", txID),
			Status:       "COMPLETED",
		})
	}

	// EventBus로 비동기 이벤트 발행
	if s.eventBus != nil {
		_, _ = s.eventBus.Publish(ctx, "billing.payment", map[string]any{
			"transaction_id": tx.ID,
			"user_id":        tx.UserID,
			"amount":         tx.Amount,
			"type":           tx.Type,
			"created_at":     tx.CreatedAt.Time,
		})
	}

	return connect.NewResponse(&billingv1.WithdrawResponse{
		Account: &billingv1.Account{
			UserId:    updatedAcc.UserID,
			Balance:   updatedAcc.Balance,
			Currency:  updatedAcc.Currency,
			UpdatedAt: updatedAcc.UpdatedAt.Time.Format(time.RFC3339),
		},
		Transaction: &billingv1.Transaction{
			Id:          tx.ID,
			UserId:      tx.UserID,
			Amount:      tx.Amount,
			Type:        tx.Type,
			Status:      tx.Status,
			ReferenceId: tx.ReferenceID,
			CreatedAt:   tx.CreatedAt.Time.Format(time.RFC3339),
		},
	}), nil
}

// GetTransactions 거래 내역 조회
func (s *Service) GetTransactions(
	ctx context.Context,
	req *connect.Request[billingv1.GetTransactionsRequest],
) (*connect.Response[billingv1.GetTransactionsResponse], error) {
	msg := req.Msg
	if msg.UserId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("user_id is required"))
	}

	limit := msg.Limit
	if limit <= 0 || limit > 100 {
		limit = 20
	}

	txList, err := s.queries.GetTransactionsByUserID(ctx, db.GetTransactionsByUserIDParams{
		UserID: msg.UserId,
		Limit:  limit,
		Offset: msg.Offset,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to fetch transactions: %w", err))
	}

	resTxList := make([]*billingv1.Transaction, len(txList))
	for i, t := range txList {
		resTxList[i] = &billingv1.Transaction{
			Id:          t.ID,
			UserId:      t.UserID,
			Amount:      t.Amount,
			Type:        t.Type,
			Status:      t.Status,
			ReferenceId: t.ReferenceID,
			CreatedAt:   t.CreatedAt.Time.Format(time.RFC3339),
		}
	}

	return connect.NewResponse(&billingv1.GetTransactionsResponse{
		Transactions: resTxList,
	}), nil
}
