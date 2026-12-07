package records

import (
	"errors"
	"math/big"
	"strings"

	"salescompel/internal/fieldtype"
)

// lineValues are the stored numbers of a line item as decimal text. Discount is
// 0 when none is stored.
type lineValues struct{ quantity, discount, unitPrice, totalExact string }

// linePrice is what a write stores. exact is the unrounded total that
// Opportunity.Amount sums.
type linePrice struct{ unit, total, exact, subtotal string }

func lineProblem(message string, fields ...string) error {
	return &APIError{Status: 400, Code: "FIELD_INTEGRITY_EXCEPTION", Message: message, Fields: fields}
}

func lineDiscountProblem() error {
	return lineProblem("Discount must be between 0 and 100", "Discount")
}

// lineValidationError keeps one answer for every Discount out of range,
// including one that the field's precision refuses before the hook runs.
func lineValidationError(_ map[string]any, err error) error {
	var api *APIError
	if errors.As(err, &api) && api.Code == "NUMBER_OUTSIDE_VALID_RANGE" && len(api.Fields) == 1 && api.Fields[0] == "Discount" {
		return lineDiscountProblem()
	}
	return err
}

// sentNumber returns a sent value at the two decimals of its field, or nil when
// it is missing, null or empty.
func sentNumber(sent map[string]any, name string, precision int) (*big.Rat, error) {
	if emptyPrice(sent[name]) {
		return nil, nil
	}
	text, err := fieldtype.Decimal(sent[name], precision, 2)
	if err != nil {
		return nil, fieldProblem("NUMBER_OUTSIDE_VALID_RANGE", "Number is outside the field's valid range", name)
	}
	return storedNumber(text)
}

func storedNumber(text string) (*big.Rat, error) {
	number, ok := new(big.Rat).SetString(text)
	if !ok {
		return nil, problem(500, "SERVER_UNAVAILABLE", "Storage operation failed")
	}
	return number, nil
}

// decimalText rounds half away from zero and never returns a negative zero.
func decimalText(number *big.Rat, scale int) string {
	text := number.FloatString(scale)
	if strings.Trim(text, "-0.") == "" {
		return strings.TrimPrefix(text, "-")
	}
	return text
}

// linePrices applies the price rules to a create (stored is nil) or an update.
// It returns nil when the write changes no price.
func linePrices(stored *lineValues, sent map[string]any) (*linePrice, error) {
	quantity, err := sentNumber(sent, "Quantity", 12)
	if err != nil {
		return nil, err
	}
	if quantity != nil && quantity.Sign() == 0 {
		return nil, lineProblem("Quantity cannot be zero", "Quantity")
	}
	discount, err := sentNumber(sent, "Discount", 5)
	if err != nil {
		return nil, lineValidationError(sent, err)
	}
	if _, present := sent["Discount"]; discount == nil && (present || stored == nil) {
		discount = new(big.Rat)
	}
	if discount != nil && (discount.Sign() < 0 || discount.Cmp(big.NewRat(100, 1)) > 0) {
		return nil, lineDiscountProblem()
	}
	unit, err := sentNumber(sent, "UnitPrice", 18)
	if err != nil {
		return nil, err
	}
	total, err := sentNumber(sent, "TotalPrice", 18)
	if err != nil {
		return nil, err
	}
	if unit != nil && unit.Sign() < 0 {
		return nil, lineProblem("Price cannot be negative", "UnitPrice")
	}
	if unit != nil && total != nil {
		return nil, lineProblem("Send either UnitPrice or TotalPrice", "UnitPrice", "TotalPrice")
	}
	if stored != nil {
		return updatedLinePrices(*stored, sent, quantity, discount, unit, total)
	}
	if unit == nil && total == nil {
		return nil, fieldProblem("REQUIRED_FIELD_MISSING", "Required value is missing", "UnitPrice")
	}
	return pricesFrom(unit, total, pricedQuantity(quantity, discount))
}

// updatedLinePrices takes nil for each number that was not sent.
func updatedLinePrices(stored lineValues, sent map[string]any, quantity, discount, unit, total *big.Rat) (*linePrice, error) {
	for _, name := range []string{"UnitPrice", "TotalPrice"} {
		if value, present := sent[name]; present && emptyPrice(value) {
			return nil, lineProblem("Price cannot be empty", name)
		}
	}
	oldQuantity, err := storedNumber(stored.quantity)
	if err != nil {
		return nil, err
	}
	oldDiscount, err := storedNumber(stored.discount)
	if err != nil {
		return nil, err
	}
	newQuantity := quantity != nil && quantity.Cmp(oldQuantity) != 0
	newDiscount := discount != nil && discount.Cmp(oldDiscount) != 0
	if !newQuantity {
		quantity = oldQuantity
	}
	if !newDiscount {
		discount = oldDiscount
	}
	priced := pricedQuantity(quantity, discount)
	if unit == nil && total == nil {
		switch {
		case newQuantity && newDiscount:
			return nil, lineProblem("Send UnitPrice or TotalPrice when Quantity and Discount change together", "Quantity", "Discount")
		case newQuantity && priced.Sign() != 0:
			total, err = storedNumber(stored.totalExact)
		case newDiscount:
			unit, err = storedNumber(stored.unitPrice)
		default:
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
	}
	return pricesFrom(unit, total, priced)
}

// pricedQuantity is the quantity less its discount: the factor between the unit
// price and the total.
func pricedQuantity(quantity, discount *big.Rat) *big.Rat {
	factor := new(big.Rat).Sub(big.NewRat(100, 1), discount)
	factor.Quo(factor, big.NewRat(100, 1))
	return factor.Mul(factor, quantity)
}

// pricesFrom derives the total from the unit price, or the unit price from the
// total when unit is nil.
func pricesFrom(unit, total, priced *big.Rat) (*linePrice, error) {
	if unit != nil {
		total = new(big.Rat).Mul(unit, priced)
	} else {
		if priced.Sign() == 0 {
			return nil, lineProblem("Total price cannot be set at 100 percent discount", "TotalPrice")
		}
		unit = new(big.Rat).Quo(total, priced)
	}
	price := linePrice{unit: decimalText(unit, 2), total: decimalText(total, 2), exact: decimalText(total, 8)}
	if strings.HasPrefix(price.unit, "-") {
		return nil, lineProblem("Price cannot be negative", "UnitPrice")
	}
	return &price, nil
}
