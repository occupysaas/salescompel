package metadata

import (
	"slices"
	"strings"
)

// isoCurrencies are the active ISO 4217 alphabetic codes CurrencyType
// accepts (D54-08), from the public ISO 4217 list. CUC is left out (S1).
var isoCurrencies = strings.Fields(`AED AFN ALL AMD ANG AOA ARS AUD AWG AZN BAM BBD BDT BGN BHD BIF BMD BND
BOB BOV BRL BSD BTN BWP BYN BZD CAD CDF CHE CHF CHW CLF CLP CNY COP COU CRC CUP CVE CZK DJF DKK DOP DZD EGP
ERN ETB EUR FJD FKP GBP GEL GHS GIP GMD GNF GTQ GYD HKD HNL HTG HUF IDR ILS INR IQD IRR ISK JMD JOD JPY KES
KGS KHR KMF KPW KRW KWD KYD KZT LAK LBP LKR LRD LSL LYD MAD MDL MGA MKD MMK MNT MOP MRU MUR MVR MWK MXN MXV
MYR MZN NAD NGN NIO NOK NPR NZD OMR PAB PEN PGK PHP PKR PLN PYG QAR RON RSD RUB RWF SAR SBD SCR SDG SEK SGD
SHP SLE SOS SRD SSP STN SVC SYP SZL THB TJS TMT TND TOP TRY TTD TWD TZS UAH UGX USD USN UYI UYU UYW UZS VED
VES VND VUV WST XAF XCD XOF XPF YER ZAR ZMW ZWG`)

// isoMinorUnits lists the codes whose minor unit isn't 2 digits.
var isoMinorUnits = map[string]int{
	"BIF": 0, "CLP": 0, "DJF": 0, "GNF": 0, "ISK": 0, "JPY": 0, "KMF": 0, "KRW": 0, "PYG": 0, "RWF": 0,
	"UGX": 0, "UYI": 0, "VND": 0, "VUV": 0, "XAF": 0, "XOF": 0, "XPF": 0,
	"BHD": 3, "IQD": 3, "JOD": 3, "KWD": 3, "LYD": 3, "OMR": 3, "TND": 3,
	"CLF": 4, "UYW": 4,
}

// ISOCodes returns the accepted currency codes in order.
func ISOCodes() []string { return slices.Clone(isoCurrencies) }

// IsISOCurrency reports whether code is an accepted ISO 4217 code.
func IsISOCurrency(code string) bool { return slices.Contains(isoCurrencies, code) }

// ISODecimals is code's ISO 4217 minor unit, the default DecimalPlaces.
func ISODecimals(code string) int {
	if d, ok := isoMinorUnits[code]; ok {
		return d
	}
	return 2
}
