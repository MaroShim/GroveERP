package db

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"grove/internal/db/postgres"
)

type pgFinanceRepo struct {
	router *pgRouter
}

func (r *pgFinanceRepo) GetAccount(ctx context.Context, code string) (*Account, error) {
	row, err := r.router.readQueries().GetAccount(ctx, code)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainPostgresAccount(row), nil
}

func (r *pgFinanceRepo) ListAccounts(ctx context.Context, accountType string, limit, offset int32) ([]*Account, int64, error) {
	total, err := r.router.readQueries().CountAccounts(ctx, accountType)
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.router.readQueries().ListAccounts(ctx, postgres.ListAccountsParams{
		Column1: accountType,
		Limit:   limit,
		Offset:  offset,
	})
	if err != nil {
		return nil, 0, err
	}
	res := make([]*Account, len(rows))
	for i, row := range rows {
		res[i] = toDomainPostgresAccount(row)
	}
	return res, total, nil
}

func (r *pgFinanceRepo) CreateAccount(ctx context.Context, account *Account) error {
	row, err := r.router.masterQueries.CreateAccount(ctx, postgres.CreateAccountParams{
		Code:      account.Code,
		Name:      account.Name,
		Type:      account.Type,
		Balance:   account.Balance,
		Status:    account.Status,
		CreatedBy: account.CreatedBy,
		UpdatedBy: account.UpdatedBy,
	})
	if err != nil {
		if isPGUniqueViolation(err) {
			return ErrDuplicateKey
		}
		return err
	}
	*account = *toDomainPostgresAccount(row)
	return nil
}

func (r *pgFinanceRepo) AdjustAccountBalance(ctx context.Context, code string, delta int64, updatedBy string) (*Account, error) {
	row, err := r.router.masterQueries.AdjustAccountBalance(ctx, postgres.AdjustAccountBalanceParams{
		Code:      code,
		Balance:   delta,
		UpdatedBy: updatedBy,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainPostgresAccount(row), nil
}

func (r *pgFinanceRepo) CreatePaymentReceipt(ctx context.Context, receipt *PaymentReceipt) error {
	row, err := r.router.masterQueries.CreatePaymentReceipt(ctx, postgres.CreatePaymentReceiptParams{
		ID:             receipt.ID,
		CustomerID:     receipt.CustomerID,
		InvoiceID:      receipt.InvoiceID,
		Amount:         receipt.Amount,
		PaymentMethod:  receipt.PaymentMethod,
		Reference:      receipt.Reference,
		Status:         receipt.Status,
		JournalEntryID: receipt.JournalEntryID,
		CreatedBy:      receipt.CreatedBy,
		UpdatedBy:      receipt.UpdatedBy,
	})
	if err != nil {
		if isPGUniqueViolation(err) {
			return ErrDuplicateKey
		}
		return err
	}
	*receipt = *toDomainPostgresPaymentReceipt(row)
	return nil
}

func (r *pgFinanceRepo) GetPaymentReceipt(ctx context.Context, id string) (*PaymentReceipt, error) {
	row, err := r.router.readQueries().GetPaymentReceipt(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainPostgresPaymentReceipt(row), nil
}

func (r *pgFinanceRepo) ListPaymentReceipts(ctx context.Context, limit, offset int32) ([]*PaymentReceipt, error) {
	rows, err := r.router.readQueries().ListPaymentReceipts(ctx, postgres.ListPaymentReceiptsParams{
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		return nil, err
	}
	res := make([]*PaymentReceipt, len(rows))
	for i, row := range rows {
		res[i] = toDomainPostgresPaymentReceipt(row)
	}
	return res, nil
}

func (r *pgFinanceRepo) CreateVendorPayment(ctx context.Context, payment *VendorPayment) error {
	row, err := r.router.masterQueries.CreateVendorPayment(ctx, postgres.CreateVendorPaymentParams{
		ID:             payment.ID,
		VendorID:       payment.VendorID,
		Amount:         payment.Amount,
		PaymentMethod:  payment.PaymentMethod,
		Reference:      payment.Reference,
		Status:         payment.Status,
		JournalEntryID: payment.JournalEntryID,
		CreatedBy:      payment.CreatedBy,
		UpdatedBy:      payment.UpdatedBy,
	})
	if err != nil {
		if isPGUniqueViolation(err) {
			return ErrDuplicateKey
		}
		return err
	}
	*payment = *toDomainPostgresVendorPayment(row)
	return nil
}

func (r *pgFinanceRepo) GetVendorPayment(ctx context.Context, id string) (*VendorPayment, error) {
	row, err := r.router.readQueries().GetVendorPayment(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainPostgresVendorPayment(row), nil
}

func (r *pgFinanceRepo) ListVendorPayments(ctx context.Context, limit, offset int32) ([]*VendorPayment, error) {
	rows, err := r.router.readQueries().ListVendorPayments(ctx, postgres.ListVendorPaymentsParams{
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		return nil, err
	}
	res := make([]*VendorPayment, len(rows))
	for i, row := range rows {
		res[i] = toDomainPostgresVendorPayment(row)
	}
	return res, nil
}

func (r *pgFinanceRepo) CreateExpenseClaim(ctx context.Context, claim *ExpenseClaim) error {
	row, err := r.router.masterQueries.CreateExpenseClaim(ctx, postgres.CreateExpenseClaimParams{
		ID:             claim.ID,
		EmployeeID:     claim.EmployeeID,
		AccountCode:    claim.AccountCode,
		Amount:         claim.Amount,
		Description:    claim.Description,
		Status:         claim.Status,
		JournalEntryID: claim.JournalEntryID,
		CreatedBy:      claim.CreatedBy,
		UpdatedBy:      claim.UpdatedBy,
	})
	if err != nil {
		if isPGUniqueViolation(err) {
			return ErrDuplicateKey
		}
		return err
	}
	*claim = *toDomainPostgresExpenseClaim(row)
	return nil
}

func (r *pgFinanceRepo) GetExpenseClaim(ctx context.Context, id string) (*ExpenseClaim, error) {
	row, err := r.router.readQueries().GetExpenseClaim(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainPostgresExpenseClaim(row), nil
}

func (r *pgFinanceRepo) UpdateExpenseClaimStatus(ctx context.Context, id, status, journalEntryID, updatedBy string) (*ExpenseClaim, error) {
	row, err := r.router.masterQueries.UpdateExpenseClaimStatus(ctx, postgres.UpdateExpenseClaimStatusParams{
		ID:             id,
		Status:         status,
		JournalEntryID: journalEntryID,
		UpdatedBy:      updatedBy,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainPostgresExpenseClaim(row), nil
}

func (r *pgFinanceRepo) ListExpenseClaims(ctx context.Context, status string, limit, offset int32) ([]*ExpenseClaim, int64, error) {
	total, err := r.router.readQueries().CountExpenseClaims(ctx, status)
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.router.readQueries().ListExpenseClaims(ctx, postgres.ListExpenseClaimsParams{
		Column1: status,
		Limit:   limit,
		Offset:  offset,
	})
	if err != nil {
		return nil, 0, err
	}
	res := make([]*ExpenseClaim, len(rows))
	for i, row := range rows {
		res[i] = toDomainPostgresExpenseClaim(row)
	}
	return res, total, nil
}

func toDomainPostgresAccount(a postgres.ChartOfAccount) *Account {
	return &Account{
		Code:      a.Code,
		Name:      a.Name,
		Type:      a.Type,
		Balance:   a.Balance,
		Status:    a.Status,
		CreatedAt: a.CreatedAt.Time,
		CreatedBy: a.CreatedBy,
		UpdatedAt: a.UpdatedAt.Time,
		UpdatedBy: a.UpdatedBy,
	}
}

func toDomainPostgresPaymentReceipt(r postgres.PaymentReceipt) *PaymentReceipt {
	return &PaymentReceipt{
		ID:             r.ID,
		CustomerID:     r.CustomerID,
		InvoiceID:      r.InvoiceID,
		Amount:         r.Amount,
		PaymentMethod:  r.PaymentMethod,
		Reference:      r.Reference,
		Status:         r.Status,
		JournalEntryID: r.JournalEntryID,
		CreatedAt:      r.CreatedAt.Time,
		CreatedBy:      r.CreatedBy,
		UpdatedAt:      r.UpdatedAt.Time,
		UpdatedBy:      r.UpdatedBy,
	}
}

func toDomainPostgresVendorPayment(p postgres.VendorPayment) *VendorPayment {
	return &VendorPayment{
		ID:             p.ID,
		VendorID:       p.VendorID,
		Amount:         p.Amount,
		PaymentMethod:  p.PaymentMethod,
		Reference:      p.Reference,
		Status:         p.Status,
		JournalEntryID: p.JournalEntryID,
		CreatedAt:      p.CreatedAt.Time,
		CreatedBy:      p.CreatedBy,
		UpdatedAt:      p.UpdatedAt.Time,
		UpdatedBy:      p.UpdatedBy,
	}
}

func toDomainPostgresExpenseClaim(e postgres.ExpenseClaim) *ExpenseClaim {
	return &ExpenseClaim{
		ID:             e.ID,
		EmployeeID:     e.EmployeeID,
		AccountCode:    e.AccountCode,
		Amount:         e.Amount,
		Description:    e.Description,
		Status:         e.Status,
		JournalEntryID: e.JournalEntryID,
		CreatedAt:      e.CreatedAt.Time,
		CreatedBy:      e.CreatedBy,
		UpdatedAt:      e.UpdatedAt.Time,
		UpdatedBy:      e.UpdatedBy,
	}
}

// --- HRM ---

type pgHRMRepo struct {
	router *pgRouter
}

func (r *pgHRMRepo) GetDepartment(ctx context.Context, id string) (*Department, error) {
	row, err := r.router.readQueries().GetDepartment(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainPostgresDepartment(row), nil
}

func (r *pgHRMRepo) GetDepartmentByCode(ctx context.Context, code string) (*Department, error) {
	row, err := r.router.readQueries().GetDepartmentByCode(ctx, code)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainPostgresDepartment(row), nil
}

func (r *pgHRMRepo) ListDepartments(ctx context.Context, limit, offset int32) ([]*Department, int64, error) {
	total, err := r.router.readQueries().CountDepartments(ctx)
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.router.readQueries().ListDepartments(ctx, postgres.ListDepartmentsParams{
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		return nil, 0, err
	}
	res := make([]*Department, len(rows))
	for i, row := range rows {
		res[i] = toDomainPostgresDepartment(row)
	}
	return res, total, nil
}

func (r *pgHRMRepo) CreateDepartment(ctx context.Context, dept *Department) error {
	row, err := r.router.masterQueries.CreateDepartment(ctx, postgres.CreateDepartmentParams{
		ID:        dept.ID,
		Code:      dept.Code,
		Name:      dept.Name,
		ParentID:  dept.ParentID,
		ManagerID: dept.ManagerID,
		CreatedBy: dept.CreatedBy,
		UpdatedBy: dept.UpdatedBy,
	})
	if err != nil {
		if isPGUniqueViolation(err) {
			return ErrDuplicateKey
		}
		return err
	}
	*dept = *toDomainPostgresDepartment(row)
	return nil
}

func (r *pgHRMRepo) GetEmployee(ctx context.Context, id string) (*Employee, error) {
	row, err := r.router.readQueries().GetEmployee(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainPostgresEmployee(row), nil
}

func (r *pgHRMRepo) GetEmployeeByNumber(ctx context.Context, number string) (*Employee, error) {
	row, err := r.router.readQueries().GetEmployeeByNumber(ctx, number)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainPostgresEmployee(row), nil
}

func (r *pgHRMRepo) GetEmployeeByUserID(ctx context.Context, userID string) (*Employee, error) {
	row, err := r.router.readQueries().GetEmployeeByUserID(ctx, userID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainPostgresEmployee(row), nil
}

func (r *pgHRMRepo) ListEmployees(ctx context.Context, departmentID, status string, limit, offset int32) ([]*Employee, int64, error) {
	total, err := r.router.readQueries().CountEmployees(ctx, postgres.CountEmployeesParams{
		Column1: departmentID,
		Column2: status,
	})
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.router.readQueries().ListEmployees(ctx, postgres.ListEmployeesParams{
		Column1: departmentID,
		Column2: status,
		Limit:   limit,
		Offset:  offset,
	})
	if err != nil {
		return nil, 0, err
	}
	res := make([]*Employee, len(rows))
	for i, row := range rows {
		res[i] = toDomainPostgresEmployee(row)
	}
	return res, total, nil
}

func (r *pgHRMRepo) CreateEmployee(ctx context.Context, emp *Employee) error {
	hireDate := pgtype.Date{Valid: false}
	if !emp.HireDate.IsZero() {
		hireDate = pgtype.Date{Time: emp.HireDate, Valid: true}
	}
	row, err := r.router.masterQueries.CreateEmployee(ctx, postgres.CreateEmployeeParams{
		ID:             emp.ID,
		UserID:         emp.UserID,
		EmployeeNumber: emp.EmployeeNumber,
		Name:           emp.Name,
		Email:          emp.Email,
		Phone:          emp.Phone,
		DepartmentID:   emp.DepartmentID,
		Position:       emp.Position,
		Status:         emp.Status,
		HireDate:       hireDate,
		CreatedBy:      emp.CreatedBy,
		UpdatedBy:      emp.UpdatedBy,
	})
	if err != nil {
		if isPGUniqueViolation(err) {
			return ErrDuplicateKey
		}
		return err
	}
	*emp = *toDomainPostgresEmployee(row)
	return nil
}

func (r *pgHRMRepo) UpdateEmployeeStatus(ctx context.Context, id, status, updatedBy string) (*Employee, error) {
	row, err := r.router.masterQueries.UpdateEmployeeStatus(ctx, postgres.UpdateEmployeeStatusParams{
		ID:        id,
		Status:    status,
		UpdatedBy: updatedBy,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainPostgresEmployee(row), nil
}

func (r *pgHRMRepo) RecordAttendance(ctx context.Context, att *Attendance) (*Attendance, error) {
	workDate := pgtype.Date{Time: att.WorkDate, Valid: true}
	row, err := r.router.masterQueries.RecordAttendance(ctx, postgres.RecordAttendanceParams{
		ID:         att.ID,
		EmployeeID: att.EmployeeID,
		WorkDate:   workDate,
		CheckIn:    att.CheckIn,
		CheckOut:   att.CheckOut,
		Status:     att.Status,
		Notes:      att.Notes,
		CreatedBy:  att.CreatedBy,
	})
	if err != nil {
		return nil, err
	}
	return toDomainPostgresAttendance(row), nil
}

func (r *pgHRMRepo) ListAttendances(ctx context.Context, employeeID string, workDate *time.Time, limit, offset int32) ([]*Attendance, int64, error) {
	dateParam := pgtype.Date{Valid: false}
	if workDate != nil && !workDate.IsZero() {
		dateParam = pgtype.Date{Time: *workDate, Valid: true}
	}
	total, err := r.router.readQueries().CountAttendances(ctx, postgres.CountAttendancesParams{
		Column1: employeeID,
		Column2: dateParam,
	})
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.router.readQueries().ListAttendances(ctx, postgres.ListAttendancesParams{
		Column1: employeeID,
		Column2: dateParam,
		Limit:   limit,
		Offset:  offset,
	})
	if err != nil {
		return nil, 0, err
	}
	res := make([]*Attendance, len(rows))
	for i, row := range rows {
		res[i] = toDomainPostgresAttendance(row)
	}
	return res, total, nil
}

func toDomainPostgresDepartment(d postgres.Department) *Department {
	return &Department{
		ID:        d.ID,
		Code:      d.Code,
		Name:      d.Name,
		ParentID:  d.ParentID,
		ManagerID: d.ManagerID,
		CreatedAt: d.CreatedAt.Time,
		CreatedBy: d.CreatedBy,
		UpdatedAt: d.UpdatedAt.Time,
		UpdatedBy: d.UpdatedBy,
	}
}

func toDomainPostgresEmployee(e postgres.Employee) *Employee {
	var hireDate time.Time
	if e.HireDate.Valid {
		hireDate = e.HireDate.Time
	}
	return &Employee{
		ID:             e.ID,
		UserID:         e.UserID,
		EmployeeNumber: e.EmployeeNumber,
		Name:           e.Name,
		Email:          e.Email,
		Phone:          e.Phone,
		DepartmentID:   e.DepartmentID,
		Position:       e.Position,
		Status:         e.Status,
		HireDate:       hireDate,
		CreatedAt:      e.CreatedAt.Time,
		CreatedBy:      e.CreatedBy,
		UpdatedAt:      e.UpdatedAt.Time,
		UpdatedBy:      e.UpdatedBy,
	}
}

func toDomainPostgresAttendance(a postgres.Attendance) *Attendance {
	var workDate time.Time
	if a.WorkDate.Valid {
		workDate = a.WorkDate.Time
	}
	return &Attendance{
		ID:         a.ID,
		EmployeeID: a.EmployeeID,
		WorkDate:   workDate,
		CheckIn:    a.CheckIn,
		CheckOut:   a.CheckOut,
		Status:     a.Status,
		Notes:      a.Notes,
		CreatedAt:  a.CreatedAt.Time,
		CreatedBy:  a.CreatedBy,
	}
}

// --- Procurement ---

type pgProcurementRepo struct {
	router *pgRouter
}

func (r *pgProcurementRepo) GetVendor(ctx context.Context, id string) (*Vendor, error) {
	row, err := r.router.readQueries().GetVendor(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainPostgresVendor(row), nil
}

func (r *pgProcurementRepo) GetVendorByCode(ctx context.Context, code string) (*Vendor, error) {
	row, err := r.router.readQueries().GetVendorByCode(ctx, code)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainPostgresVendor(row), nil
}

func (r *pgProcurementRepo) ListVendors(ctx context.Context, limit, offset int32) ([]*Vendor, int64, error) {
	total, err := r.router.readQueries().CountVendors(ctx)
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.router.readQueries().ListVendors(ctx, postgres.ListVendorsParams{
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		return nil, 0, err
	}
	res := make([]*Vendor, len(rows))
	for i, row := range rows {
		res[i] = toDomainPostgresVendor(row)
	}
	return res, total, nil
}

func (r *pgProcurementRepo) CreateVendor(ctx context.Context, v *Vendor) error {
	row, err := r.router.masterQueries.CreateVendor(ctx, postgres.CreateVendorParams{
		ID:           v.ID,
		Code:         v.Code,
		Name:         v.Name,
		ContactEmail: v.ContactEmail,
		ContactPhone: v.ContactPhone,
		PaymentTerms: v.PaymentTerms,
		Status:       v.Status,
		CreatedBy:    v.CreatedBy,
		UpdatedBy:    v.UpdatedBy,
	})
	if err != nil {
		return err
	}
	*v = *toDomainPostgresVendor(row)
	return nil
}

func (r *pgProcurementRepo) GetPurchaseOrder(ctx context.Context, id string) (*PurchaseOrder, error) {
	row, err := r.router.readQueries().GetPurchaseOrder(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	items, err := r.router.readQueries().ListPurchaseOrderItems(ctx, id)
	if err != nil {
		return nil, err
	}
	po := toDomainPostgresPurchaseOrder(row)
	po.Items = make([]*PurchaseOrderItem, len(items))
	for i, it := range items {
		po.Items[i] = toDomainPostgresPurchaseOrderItem(it)
	}
	return po, nil
}

func (r *pgProcurementRepo) GetPurchaseOrderByNumber(ctx context.Context, poNumber string) (*PurchaseOrder, error) {
	row, err := r.router.readQueries().GetPurchaseOrderByNumber(ctx, poNumber)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return r.GetPurchaseOrder(ctx, row.ID)
}

func (r *pgProcurementRepo) ListPurchaseOrders(ctx context.Context, vendorID, status string, limit, offset int32) ([]*PurchaseOrder, int64, error) {
	total, err := r.router.readQueries().CountPurchaseOrders(ctx, postgres.CountPurchaseOrdersParams{
		Column1: vendorID,
		Column2: status,
	})
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.router.readQueries().ListPurchaseOrders(ctx, postgres.ListPurchaseOrdersParams{
		Column1: vendorID,
		Column2: status,
		Limit:   limit,
		Offset:  offset,
	})
	if err != nil {
		return nil, 0, err
	}
	res := make([]*PurchaseOrder, len(rows))
	for i, row := range rows {
		res[i] = toDomainPostgresPurchaseOrder(row)
	}
	return res, total, nil
}

func (r *pgProcurementRepo) CreatePurchaseOrder(ctx context.Context, po *PurchaseOrder, items []*PurchaseOrderItem) error {
	tx, err := r.router.masterPool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	qtx := r.router.masterQueries.WithTx(tx)
	row, err := qtx.CreatePurchaseOrder(ctx, postgres.CreatePurchaseOrderParams{
		ID:          po.ID,
		PoNumber:    po.PONumber,
		VendorID:    po.VendorID,
		TotalAmount: po.TotalAmount,
		Status:      po.Status,
		CreatedBy:   po.CreatedBy,
		UpdatedBy:   po.UpdatedBy,
	})
	if err != nil {
		return err
	}

	resItems := make([]*PurchaseOrderItem, len(items))
	for i, it := range items {
		itemRow, err := qtx.CreatePurchaseOrderItem(ctx, postgres.CreatePurchaseOrderItemParams{
			ID:        it.ID,
			PoID:      po.ID,
			ItemID:    it.ItemID,
			Quantity:  it.Quantity,
			UnitPrice: it.UnitPrice,
			Subtotal:  it.Subtotal,
			CreatedBy: it.CreatedBy,
		})
		if err != nil {
			return err
		}
		resItems[i] = toDomainPostgresPurchaseOrderItem(itemRow)
	}

	if err := tx.Commit(ctx); err != nil {
		return err
	}

	*po = *toDomainPostgresPurchaseOrder(row)
	po.Items = resItems
	return nil
}

func (r *pgProcurementRepo) UpdatePurchaseOrderStatus(ctx context.Context, id, status, updatedBy string) error {
	_, err := r.router.masterQueries.UpdatePurchaseOrderStatus(ctx, postgres.UpdatePurchaseOrderStatusParams{
		ID:        id,
		Status:    status,
		UpdatedBy: updatedBy,
	})
	return err
}

func (r *pgProcurementRepo) CreateGoodsReceipt(ctx context.Context, gr *GoodsReceipt) error {
	row, err := r.router.masterQueries.CreateGoodsReceipt(ctx, postgres.CreateGoodsReceiptParams{
		ID:             gr.ID,
		PoID:           gr.POID,
		WarehouseID:    gr.WarehouseID,
		Quantity:       gr.Quantity,
		Status:         gr.Status,
		JournalEntryID: gr.JournalEntryID,
		ReceivedBy:     gr.ReceivedBy,
	})
	if err != nil {
		return err
	}
	*gr = *toDomainPostgresGoodsReceipt(row)
	return nil
}

func (r *pgProcurementRepo) GetGoodsReceipt(ctx context.Context, id string) (*GoodsReceipt, error) {
	row, err := r.router.readQueries().GetGoodsReceipt(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainPostgresGoodsReceipt(row), nil
}

func (r *pgProcurementRepo) ListGoodsReceipts(ctx context.Context, poID string, limit, offset int32) ([]*GoodsReceipt, int64, error) {
	total, err := r.router.readQueries().CountGoodsReceipts(ctx, poID)
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.router.readQueries().ListGoodsReceipts(ctx, postgres.ListGoodsReceiptsParams{
		Column1: poID,
		Limit:   limit,
		Offset:  offset,
	})
	if err != nil {
		return nil, 0, err
	}
	res := make([]*GoodsReceipt, len(rows))
	for i, row := range rows {
		res[i] = toDomainPostgresGoodsReceipt(row)
	}
	return res, total, nil
}

func (r *pgProcurementRepo) ReceivePOItem(ctx context.Context, poID, itemID string, qty int32, updatedBy string) (*PurchaseOrderItem, string, error) {
	if qty <= 0 {
		return nil, "", ErrInvalidFulfillmentQty
	}
	if updatedBy == "" {
		updatedBy = "system"
	}
	item := &PurchaseOrderItem{}
	var createdAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`WITH upd AS (
			UPDATE purchase_order_items
			SET received_quantity = received_quantity + $3
			WHERE po_id = $1 AND item_id = $2 AND received_quantity + $3 <= quantity
			RETURNING id, po_id, item_id, quantity, received_quantity, unit_price, subtotal, created_at, created_by
		)
		SELECT id, po_id, item_id, quantity, received_quantity, unit_price, subtotal, created_at, created_by
		FROM upd`,
		poID, itemID, qty,
	).Scan(&item.ID, &item.POID, &item.ItemID, &item.Quantity, &item.ReceivedQuantity, &item.UnitPrice, &item.Subtotal, &createdAt, &item.CreatedBy)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			var cnt int
			_ = r.router.masterPool.QueryRow(ctx, `SELECT COUNT(*) FROM purchase_order_items WHERE po_id = $1 AND item_id = $2`, poID, itemID).Scan(&cnt)
			if cnt == 0 {
				return nil, "", ErrNotFound
			}
			return nil, "", ErrOverFulfillment
		}
		return nil, "", err
	}
	item.CreatedAt = createdAt.Time

	var remaining int
	if err := r.router.masterPool.QueryRow(ctx, `SELECT COUNT(*) FROM purchase_order_items WHERE po_id = $1 AND received_quantity < quantity`, poID).Scan(&remaining); err != nil {
		return nil, "", err
	}
	newStatus := "PARTIALLY_RECEIVED"
	if remaining == 0 {
		newStatus = "RECEIVED"
	}
	if _, err := r.router.masterPool.Exec(ctx, `UPDATE purchase_orders SET status = $2, updated_at = CURRENT_TIMESTAMP, updated_by = $3 WHERE id = $1`, poID, newStatus, updatedBy); err != nil {
		return nil, "", err
	}
	return item, newStatus, nil
}

func (r *pgProcurementRepo) CreateVendorReturn(ctx context.Context, vr *VendorReturn) error {
	var createdAt, updatedAt pgtype.Timestamptz
	err := r.router.masterPool.QueryRow(ctx,
		`INSERT INTO vendor_returns (id, po_id, gr_id, vendor_id, item_id, warehouse_id, quantity, return_amount, reason, status, journal_entry_id, created_by, updated_by)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
		 RETURNING created_at, updated_at`,
		vr.ID, vr.POID, vr.GRID, vr.VendorID, vr.ItemID, vr.WarehouseID, vr.Quantity, vr.ReturnAmount, vr.Reason, vr.Status, vr.JournalEntryID, vr.CreatedBy, vr.UpdatedBy,
	).Scan(&createdAt, &updatedAt)
	if err != nil {
		return err
	}
	vr.CreatedAt = createdAt.Time
	vr.UpdatedAt = updatedAt.Time
	return nil
}

func (r *pgProcurementRepo) ListVendorReturns(ctx context.Context, poID string) ([]*VendorReturn, error) {
	rows, err := r.router.readPool().Query(ctx,
		`SELECT id, po_id, gr_id, vendor_id, item_id, warehouse_id, quantity, return_amount, reason, status, journal_entry_id, created_at, created_by, updated_at, updated_by
		 FROM vendor_returns WHERE po_id = $1 ORDER BY created_at ASC`, poID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var res []*VendorReturn
	for rows.Next() {
		vr := &VendorReturn{}
		var createdAt, updatedAt pgtype.Timestamptz
		if err := rows.Scan(&vr.ID, &vr.POID, &vr.GRID, &vr.VendorID, &vr.ItemID, &vr.WarehouseID,
			&vr.Quantity, &vr.ReturnAmount, &vr.Reason, &vr.Status, &vr.JournalEntryID,
			&createdAt, &vr.CreatedBy, &updatedAt, &vr.UpdatedBy); err != nil {
			return nil, err
		}
		vr.CreatedAt = createdAt.Time
		vr.UpdatedAt = updatedAt.Time
		res = append(res, vr)
	}
	return res, rows.Err()
}

func toDomainPostgresVendor(v postgres.Vendor) *Vendor {
	return &Vendor{
		ID:           v.ID,
		Code:         v.Code,
		Name:         v.Name,
		ContactEmail: v.ContactEmail,
		ContactPhone: v.ContactPhone,
		PaymentTerms: v.PaymentTerms,
		Status:       v.Status,
		CreatedAt:    v.CreatedAt.Time,
		CreatedBy:    v.CreatedBy,
		UpdatedAt:    v.UpdatedAt.Time,
		UpdatedBy:    v.UpdatedBy,
	}
}

func toDomainPostgresPurchaseOrder(po postgres.PurchaseOrder) *PurchaseOrder {
	return &PurchaseOrder{
		ID:          po.ID,
		PONumber:    po.PoNumber,
		VendorID:    po.VendorID,
		TotalAmount: po.TotalAmount,
		Status:      po.Status,
		CreatedAt:   po.CreatedAt.Time,
		CreatedBy:   po.CreatedBy,
		UpdatedAt:   po.UpdatedAt.Time,
		UpdatedBy:   po.UpdatedBy,
	}
}

func toDomainPostgresPurchaseOrderItem(it postgres.PurchaseOrderItem) *PurchaseOrderItem {
	return &PurchaseOrderItem{
		ID:        it.ID,
		POID:      it.PoID,
		ItemID:    it.ItemID,
		Quantity:  it.Quantity,
		UnitPrice: it.UnitPrice,
		Subtotal:  it.Subtotal,
		CreatedAt: it.CreatedAt.Time,
		CreatedBy: it.CreatedBy,
	}
}

func toDomainPostgresGoodsReceipt(gr postgres.GoodsReceipt) *GoodsReceipt {
	return &GoodsReceipt{
		ID:             gr.ID,
		POID:           gr.PoID,
		WarehouseID:    gr.WarehouseID,
		Quantity:       gr.Quantity,
		Status:         gr.Status,
		JournalEntryID: gr.JournalEntryID,
		ReceivedAt:     gr.ReceivedAt.Time,
		ReceivedBy:     gr.ReceivedBy,
	}
}

// --- Payroll ---

type pgPayrollRepo struct {
	router *pgRouter
}

func (r *pgPayrollRepo) CreateSalaryStructure(ctx context.Context, s *SalaryStructure) error {
	now := pgtype.Timestamptz{Time: time.Now(), Valid: true}
	if !s.CreatedAt.IsZero() {
		now.Time = s.CreatedAt
	}
	row, err := r.router.masterQueries.CreateSalaryStructure(ctx, postgres.CreateSalaryStructureParams{
		ID:                 s.ID,
		EmployeeID:         s.EmployeeID,
		BaseSalary:         s.BaseSalary,
		MealAllowance:      s.MealAllowance,
		TransportAllowance: s.TransportAllowance,
		Status:             s.Status,
		CreatedAt:          now,
		CreatedBy:          s.CreatedBy,
		UpdatedAt:          now,
		UpdatedBy:          s.UpdatedBy,
	})
	if err != nil {
		return err
	}
	*s = *toDomainPostgresSalaryStructure(row)
	return nil
}

func (r *pgPayrollRepo) GetSalaryStructureByEmployee(ctx context.Context, employeeID string) (*SalaryStructure, error) {
	row, err := r.router.readQueries().GetSalaryStructureByEmployee(ctx, employeeID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainPostgresSalaryStructure(row), nil
}

func (r *pgPayrollRepo) ListSalaryStructures(ctx context.Context, limit, offset int32) ([]*SalaryStructure, int64, error) {
	total, err := r.router.readQueries().CountSalaryStructures(ctx)
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.router.readQueries().ListSalaryStructures(ctx, postgres.ListSalaryStructuresParams{
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		return nil, 0, err
	}
	list := make([]*SalaryStructure, len(rows))
	for i, row := range rows {
		list[i] = toDomainPostgresSalaryStructure(row)
	}
	return list, total, nil
}

func (r *pgPayrollRepo) ListActiveSalaryStructures(ctx context.Context) ([]*SalaryStructure, error) {
	rows, err := r.router.readQueries().ListActiveSalaryStructures(ctx)
	if err != nil {
		return nil, err
	}
	list := make([]*SalaryStructure, len(rows))
	for i, row := range rows {
		list[i] = toDomainPostgresSalaryStructure(row)
	}
	return list, nil
}

func (r *pgPayrollRepo) CreatePayrollRun(ctx context.Context, run *PayrollRun) error {
	now := pgtype.Timestamptz{Time: time.Now(), Valid: true}
	if !run.CreatedAt.IsZero() {
		now.Time = run.CreatedAt
	}
	row, err := r.router.masterQueries.CreatePayrollRun(ctx, postgres.CreatePayrollRunParams{
		ID:             run.ID,
		RunNumber:      run.RunNumber,
		PeriodMonth:    run.PeriodMonth,
		TotalGross:     run.TotalGross,
		TotalDeduction: run.TotalDeduction,
		TotalNet:       run.TotalNet,
		Status:         run.Status,
		JournalEntryID: run.JournalEntryID,
		CreatedAt:      now,
		CreatedBy:      run.CreatedBy,
		UpdatedAt:      now,
		UpdatedBy:      run.UpdatedBy,
	})
	if err != nil {
		if isPGUniqueViolation(err) {
			return ErrDuplicateKey
		}
		return err
	}
	*run = *toDomainPostgresPayrollRun(row)
	return nil
}

func (r *pgPayrollRepo) GetPayrollRun(ctx context.Context, id string) (*PayrollRun, error) {
	row, err := r.router.readQueries().GetPayrollRun(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDomainPostgresPayrollRun(row), nil
}

func (r *pgPayrollRepo) ListPayrollRuns(ctx context.Context, limit, offset int32) ([]*PayrollRun, int64, error) {
	total, err := r.router.readQueries().CountPayrollRuns(ctx)
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.router.readQueries().ListPayrollRuns(ctx, postgres.ListPayrollRunsParams{
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		return nil, 0, err
	}
	list := make([]*PayrollRun, len(rows))
	for i, row := range rows {
		list[i] = toDomainPostgresPayrollRun(row)
	}
	return list, total, nil
}

func (r *pgPayrollRepo) UpdatePayrollRunStatus(ctx context.Context, id, status, journalEntryID, updatedBy string) error {
	return r.router.masterQueries.UpdatePayrollRunStatus(ctx, postgres.UpdatePayrollRunStatusParams{
		ID:             id,
		Status:         status,
		JournalEntryID: journalEntryID,
		UpdatedBy:      updatedBy,
	})
}

func (r *pgPayrollRepo) CreatePayslip(ctx context.Context, p *Payslip) error {
	now := pgtype.Timestamptz{Time: time.Now(), Valid: true}
	if !p.CreatedAt.IsZero() {
		now.Time = p.CreatedAt
	}
	row, err := r.router.masterQueries.CreatePayslip(ctx, postgres.CreatePayslipParams{
		ID:                  p.ID,
		PayrollRunID:        p.PayrollRunID,
		EmployeeID:          p.EmployeeID,
		BaseSalary:          p.BaseSalary,
		MealAllowance:       p.MealAllowance,
		TransportAllowance:  p.TransportAllowance,
		GrossPay:            p.GrossPay,
		NationalPension:     p.NationalPension,
		HealthInsurance:     p.HealthInsurance,
		EmploymentInsurance: p.EmploymentInsurance,
		IncomeTax:           p.IncomeTax,
		TotalDeduction:      p.TotalDeduction,
		NetPay:              p.NetPay,
		Status:              p.Status,
		CreatedAt:           now,
		CreatedBy:           p.CreatedBy,
	})
	if err != nil {
		return err
	}
	*p = *toDomainPostgresPayslip(row)
	return nil
}

func (r *pgPayrollRepo) ListPayslipsByRun(ctx context.Context, runID string) ([]*Payslip, error) {
	rows, err := r.router.readQueries().ListPayslipsByRun(ctx, runID)
	if err != nil {
		return nil, err
	}
	list := make([]*Payslip, len(rows))
	for i, row := range rows {
		list[i] = toDomainPostgresPayslip(row)
	}
	return list, nil
}

func (r *pgPayrollRepo) ListPayslipsByEmployee(ctx context.Context, employeeID string, limit, offset int32) ([]*Payslip, int64, error) {
	total, err := r.router.readQueries().CountPayslipsByEmployee(ctx, employeeID)
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.router.readQueries().ListPayslipsByEmployee(ctx, postgres.ListPayslipsByEmployeeParams{
		EmployeeID: employeeID,
		Limit:      limit,
		Offset:     offset,
	})
	if err != nil {
		return nil, 0, err
	}
	list := make([]*Payslip, len(rows))
	for i, row := range rows {
		list[i] = toDomainPostgresPayslip(row)
	}
	return list, total, nil
}

func toDomainPostgresSalaryStructure(s postgres.SalaryStructure) *SalaryStructure {
	return &SalaryStructure{
		ID:                 s.ID,
		EmployeeID:         s.EmployeeID,
		BaseSalary:         s.BaseSalary,
		MealAllowance:      s.MealAllowance,
		TransportAllowance: s.TransportAllowance,
		Status:             s.Status,
		CreatedAt:          s.CreatedAt.Time,
		CreatedBy:          s.CreatedBy,
		UpdatedAt:          s.UpdatedAt.Time,
		UpdatedBy:          s.UpdatedBy,
	}
}

func toDomainPostgresPayrollRun(r postgres.PayrollRun) *PayrollRun {
	return &PayrollRun{
		ID:             r.ID,
		RunNumber:      r.RunNumber,
		PeriodMonth:    r.PeriodMonth,
		TotalGross:     r.TotalGross,
		TotalDeduction: r.TotalDeduction,
		TotalNet:       r.TotalNet,
		Status:         r.Status,
		JournalEntryID: r.JournalEntryID,
		CreatedAt:      r.CreatedAt.Time,
		CreatedBy:      r.CreatedBy,
		UpdatedAt:      r.UpdatedAt.Time,
		UpdatedBy:      r.UpdatedBy,
	}
}

func toDomainPostgresPayslip(p postgres.Payslip) *Payslip {
	return &Payslip{
		ID:                  p.ID,
		PayrollRunID:        p.PayrollRunID,
		EmployeeID:          p.EmployeeID,
		BaseSalary:          p.BaseSalary,
		MealAllowance:       p.MealAllowance,
		TransportAllowance:  p.TransportAllowance,
		GrossPay:            p.GrossPay,
		NationalPension:     p.NationalPension,
		HealthInsurance:     p.HealthInsurance,
		EmploymentInsurance: p.EmploymentInsurance,
		IncomeTax:           p.IncomeTax,
		TotalDeduction:      p.TotalDeduction,
		NetPay:              p.NetPay,
		Status:              p.Status,
		CreatedAt:           p.CreatedAt.Time,
		CreatedBy:           p.CreatedBy,
	}
}

// pgTx implements Tx for PostgreSQL transactions.
