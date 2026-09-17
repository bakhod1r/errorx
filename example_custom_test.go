package errorx_test

import (
	"fmt"
	"net/http/httptest"

	"github.com/bakhod1r/errorx"
)

// Applications register their own codes at startup. From then on the code is
// indistinguishable from a built-in one: the registry answers for its status,
// severity, layer, and localized message, and WriteProblem renders it.
func ExampleRegisterError() {
	errorx.MustRegisterError(errorx.CustomError{
		Code:        "WALLET_INSUFFICIENT_FUNDS",
		Numeric:     "6001",
		HTTPStatus:  409,
		Severity:    errorx.SeverityMedium,
		Category:    errorx.CategoryBusiness,
		Layer:       errorx.LayerDomain,
		ServiceCode: errorx.ErrServiceBusinessRule,
		Message: errorx.UserMessage{
			En: "Your balance is too low for this transfer.",
			Uz: "Balansingiz bu o'tkazma uchun yetarli emas.",
			Ru: "На балансе недостаточно средств для перевода.",
		},
	})
	defer errorx.UnregisterError("WALLET_INSUFFICIENT_FUNDS")

	err := errorx.New("WALLET_INSUFFICIENT_FUNDS", "balance 40 < amount 100").
		WithField("balance", 40)

	rec := httptest.NewRecorder()
	_ = errorx.WriteProblem(rec, err, "/wallet/transfer")

	fmt.Println(rec.Code)
	fmt.Println(rec.Body.String())
	// Output:
	// 409
	// {"type":"about:blank","title":"Your balance is too low for this transfer.","status":409,"instance":"/wallet/transfer","code":"WALLET_INSUFFICIENT_FUNDS","numeric_code":6001}
}

// A definition the registry cannot answer for is rejected at registration
// rather than at the first request that hits it.
func ExampleRegisterError_validation() {
	err := errorx.RegisterError(errorx.CustomError{
		Code:    "ORDER_REJECTED",
		Numeric: "1012", // already owned by NOT_FOUND
		Message: errorx.UserMessage{En: "The order was rejected."},
	})
	fmt.Println(err)
	// Output:
	// errorx: cannot register "ORDER_REJECTED": numeric code 1012 is already used by "NOT_FOUND"
}
