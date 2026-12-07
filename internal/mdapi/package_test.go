package mdapi

import (
	"reflect"
	"testing"
)

func TestPackage(t *testing.T) {
	p := Package{"65.0", []PackageType{{"CustomObject", []string{"Compat_P35_Obj__c", "*"}}}}
	got, e := ParsePackage(p.Marshal())
	if e != nil || !reflect.DeepEqual(p, got) {
		t.Fatal(got, e)
	}
}
