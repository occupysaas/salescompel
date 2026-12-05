package records

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

const (
	zeroQuantity   = "FIELD_INTEGRITY_EXCEPTION|Quantity cannot be zero|Quantity"
	badDiscount    = "FIELD_INTEGRITY_EXCEPTION|Discount must be between 0 and 100|Discount"
	negativePrice  = "FIELD_INTEGRITY_EXCEPTION|Price cannot be negative|UnitPrice"
	bothPrices     = "FIELD_INTEGRITY_EXCEPTION|Send either UnitPrice or TotalPrice|UnitPrice,TotalPrice"
	noPrice        = "REQUIRED_FIELD_MISSING|Required value is missing|UnitPrice"
	emptyUnit      = "FIELD_INTEGRITY_EXCEPTION|Price cannot be empty|UnitPrice"
	emptyTotal     = "FIELD_INTEGRITY_EXCEPTION|Price cannot be empty|TotalPrice"
	freeTotal      = "FIELD_INTEGRITY_EXCEPTION|Total price cannot be set at 100 percent discount|TotalPrice"
	changeTogether = "FIELD_INTEGRITY_EXCEPTION|Send UnitPrice or TotalPrice when Quantity and Discount change together|Quantity,Discount"
	outOfRange     = "NUMBER_OUTSIDE_VALID_RANGE|Number is outside the field's valid range|"
	unpriced       = "no price written"
)

// sentValues reads "Quantity=3 Discount=null". An empty value is an empty string.
func sentValues(text string) map[string]any {
	out := map[string]any{}
	for _, pair := range strings.Fields(text) {
		name, value, _ := strings.Cut(pair, "=")
		switch value {
		case "null":
			out[name] = nil
		case "":
			out[name] = ""
		default:
			out[name] = json.Number(value)
		}
	}
	return out
}

func TestLinePrices(t *testing.T) {
	line := func(quantity, unit, discount, exact string) *lineValues {
		return &lineValues{quantity: quantity, unitPrice: unit, discount: discount, totalExact: exact}
	}
	hundreds := line("100.00", "100.00", "0", "10000.00000000")
	pair := line("2.00", "50.00", "0", "100.00000000")
	half := line("0.50", "19.99", "0", "9.99500000")
	third := line("3.00", "33.33", "0", "100.00000000")
	free := line("1.00", "50.00", "100.00", "0.00000000")
	reduced := line("3.00", "10.00", "10.00", "27.00000000")
	ten := line("10.00", "5.00", "0", "50.00000000")
	for _, tc := range []struct {
		name   string
		stored *lineValues // nil on create
		sent   string
		want   string // "unit total exact", unpriced or "code|message|fields"
	}{
		{"unit price", nil, "Quantity=3 UnitPrice=33.33", "33.33 99.99 99.99000000"},
		{"unit price with a discount", nil, "Quantity=2.5 UnitPrice=19.99 Discount=10", "19.99 44.98 44.97750000"},
		{"half a cent rounds up", nil, "Quantity=0.5 UnitPrice=19.99", "19.99 10.00 9.99500000"},
		{"half a cent rounds away from zero", nil, "Quantity=-0.5 UnitPrice=19.99", "19.99 -10.00 -9.99500000"},
		{"total price", nil, "Quantity=3 TotalPrice=100", "33.33 100.00 100.00000000"},
		{"total price with a discount", nil, "Quantity=1 TotalPrice=10 Discount=33.33", "15.00 10.00 10.00000000"},
		{"a sent number is rounded first", nil, "Quantity=2 UnitPrice=3.335", "3.34 6.68 6.68000000"},
		{"a sent total is rounded first", nil, "Quantity=1 TotalPrice=3.335", "3.34 3.34 3.34000000"},
		{"a sent discount is rounded first", nil, "Quantity=1 UnitPrice=100 Discount=0.005", "100.00 99.99 99.99000000"},
		{"negative quantity", nil, "Quantity=-2 UnitPrice=10", "10.00 -20.00 -20.00000000"},
		{"negative quantity and total", nil, "Quantity=-2 TotalPrice=-20", "10.00 -20.00 -20.00000000"},
		{"all discounted", nil, "Quantity=1 UnitPrice=50 Discount=100", "50.00 0.00 0.00000000"},
		{"null total on create", nil, "Quantity=1 UnitPrice=10 TotalPrice=null", "10.00 10.00 10.00000000"},
		{"empty unit price on create", nil, "Quantity=1 UnitPrice= TotalPrice=10", "10.00 10.00 10.00000000"},
		{"null discount on create", nil, "Quantity=1 UnitPrice=10 Discount=null", "10.00 10.00 10.00000000"},
		{"empty discount on create", nil, "Quantity=1 UnitPrice=10 Discount=", "10.00 10.00 10.00000000"},
		{"zero price", nil, "Quantity=2 UnitPrice=0", "0.00 0.00 0.00000000"},
		{"negative that rounds to zero", nil, "Quantity=1 UnitPrice=-0.004", "0.00 0.00 0.00000000"},
		{"computed price that rounds to zero", nil, "Quantity=10 TotalPrice=-0.01", "0.00 -0.01 -0.01000000"},
		{"beyond a float", nil, "Quantity=1 UnitPrice=9007199254740993.01", "9007199254740993.01 9007199254740993.01 9007199254740993.01000000"},
		{"computed negative price", nil, "Quantity=1 TotalPrice=-5", negativePrice},
		{"sent negative price", nil, "Quantity=1 UnitPrice=-5", negativePrice},
		{"zero quantity", nil, "Quantity=0 UnitPrice=10", zeroQuantity},
		{"quantity that rounds to zero", nil, "Quantity=0.004 UnitPrice=10", zeroQuantity},
		{"discount above 100", nil, "Quantity=1 UnitPrice=10 Discount=100.01", badDiscount},
		{"discount below 0", nil, "Quantity=1 UnitPrice=10 Discount=-0.01", badDiscount},
		{"discount beyond its precision", nil, "Quantity=1 UnitPrice=10 Discount=1000", badDiscount},
		{"price beyond its precision", nil, "Quantity=1 UnitPrice=10000000000000000", outOfRange + "UnitPrice"},
		{"no price", nil, "Quantity=1", noPrice},
		{"null and empty price", nil, "Quantity=1 UnitPrice=null TotalPrice=", noPrice},
		{"both prices", nil, "Quantity=1 UnitPrice=10 TotalPrice=10", bothPrices},
		{"total price at full discount", nil, "Quantity=1 TotalPrice=10 Discount=100", freeTotal},

		{"quantity holds the total", hundreds, "Quantity=10", "1000.00 10000.00 10000.00000000"},
		{"discount holds the unit price", pair, "Discount=25", "50.00 75.00 75.00000000"},
		{"same quantity", half, "Quantity=0.5", unpriced},
		{"same quantity after rounding", half, "Quantity=0.504", unpriced},
		{"quantity holds the exact total", half, "Quantity=1", "10.00 10.00 9.99500000"},
		{"zero discount where none is stored", third, "Discount=0", unpriced},
		{"null discount where none is stored", third, "Discount=null", unpriced},
		{"empty discount where none is stored", third, "Discount=", unpriced},
		{"nothing about the price", third, "Description=Text", unpriced},
		{"quantity at full discount", free, "Quantity=2", unpriced},
		{"discount removed", free, "Discount=null", "50.00 50.00 50.00000000"},
		{"total price at stored full discount", free, "TotalPrice=10", freeTotal},
		{"total price as the discount is removed", free, "TotalPrice=10 Discount=0", "10.00 10.00 10.00000000"},
		{"unit price with the stored discount", reduced, "UnitPrice=20", "20.00 54.00 54.00000000"},
		{"total price with the stored discount", reduced, "TotalPrice=54", "20.00 54.00 54.00000000"},
		{"unit price, quantity and discount", pair, "UnitPrice=20 Quantity=3 Discount=10", "20.00 54.00 54.00000000"},
		{"total price, quantity and discount", pair, "TotalPrice=90 Quantity=2 Discount=10", "50.00 90.00 90.00000000"},
		{"the same on another line", hundreds, "TotalPrice=90 Quantity=2 Discount=10", "50.00 90.00 90.00000000"},
		{"quantity with the stored discount sent", reduced, "Quantity=6 Discount=10", "5.00 27.00 27.00000000"},
		{"discount with the stored quantity sent", pair, "Quantity=2 Discount=25", "50.00 75.00 75.00000000"},
		{"quantity with a null discount where none is stored", pair, "Quantity=4 Discount=null", "25.00 100.00 100.00000000"},
		{"computed negative price on update", ten, "Quantity=-10", negativePrice},
		{"sent negative price on update", ten, "UnitPrice=-1", negativePrice},
		{"quantity and discount", pair, "Quantity=4 Discount=10", changeTogether},
		{"quantity and a removed discount", reduced, "Quantity=6 Discount=null", changeTogether},
		{"both prices on update", pair, "UnitPrice=10 TotalPrice=20", bothPrices},
		{"null unit price on update", pair, "UnitPrice=null", emptyUnit},
		{"empty unit price on update", pair, "UnitPrice=", emptyUnit},
		{"null total price on update", pair, "TotalPrice=null", emptyTotal},
		{"empty total price on update", pair, "TotalPrice=", emptyTotal},
		{"null total price beside a unit price", pair, "UnitPrice=10 TotalPrice=null", emptyTotal},
		{"zero quantity on update", pair, "Quantity=0", zeroQuantity},
		{"discount above 100 on update", pair, "Discount=100.01", badDiscount},
	} {
		t.Run(tc.name, func(t *testing.T) {
			price, err := linePrices(tc.stored, sentValues(tc.sent))
			got := unpriced
			var api *APIError
			switch {
			case errors.As(err, &api):
				got = api.Code + "|" + api.Message + "|" + strings.Join(api.Fields, ",")
				if api.Status != 400 {
					t.Errorf("status %d", api.Status)
				}
			case err != nil:
				t.Fatal(err)
			case price != nil:
				got = price.unit + " " + price.total + " " + price.exact
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
