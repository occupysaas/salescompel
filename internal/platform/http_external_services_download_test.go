package platform

import "testing"

func TestServiceAttachmentRefusesInvalidName(t *testing.T) {
	t.Parallel()
	cases := []struct{ name, ext, want string }{
		{"Billing_API", "yaml", `attachment; filename="Billing_API.yaml"`},
		{"Pay", "json", `attachment; filename="Pay.json"`},
		{`x"; filename="evil.html`, "json", `attachment; filename="external_service.json"`},
		{"a\r\nSet-Cookie: s=1", "json", `attachment; filename="external_service.json"`},
		{"", "yaml", `attachment; filename="external_service.yaml"`},
		{"two__under", "json", `attachment; filename="external_service.json"`},
		{"Café", "json", `attachment; filename="external_service.json"`},
	}
	for _, c := range cases {
		if got := serviceAttachment(c.name, c.ext); got != c.want {
			t.Errorf("serviceAttachment(%q, %q) = %q, want %q", c.name, c.ext, got, c.want)
		}
	}
}
