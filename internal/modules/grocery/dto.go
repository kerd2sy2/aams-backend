package grocery

import "delivery-backend/internal/domain"

type GroceryTransaction = domain.GroceryTransaction

type CreateGroceryTransactionRequest struct {
	Type          string  `json:"type" binding:"required"`
	Amount        float64 `json:"amount" binding:"required"`
	PaymentMethod string  `json:"payment_method"`
	Description   string  `json:"description"`
	ImageURL      string  `json:"image_url"`
	Date          string  `json:"date"`
}

type UpdateGroceryTransactionRequest struct {
	Type          *string  `json:"type"`
	Amount        *float64 `json:"amount"`
	PaymentMethod *string  `json:"payment_method"`
	Description   *string  `json:"description"`
	ImageURL      *string  `json:"image_url"`
	Date          *string  `json:"date"`
}

type GrocerySummary struct {
	TotalPurchases   float64 `json:"total_purchases"`
	TotalPayments    float64 `json:"total_payments"`
	BalanceOwed      float64 `json:"balance_owed"`
	TransactionCount int64   `json:"transaction_count"`
}

type GroceryListResponse struct {
	Summary      GrocerySummary       `json:"summary"`
	Transactions []GroceryTransaction `json:"transactions"`
}
