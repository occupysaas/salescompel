package platform

import "testing"

func TestCampaignPickerQueries(t *testing.T) {
	f := newWriteFixture(t)
	campaign := mustCreate(t, f, f.user, "Campaign", map[string]any{"Name": "Conference"})
	other := mustCreate(t, f, f.user, "Campaign", map[string]any{"Name": "Workshop"})
	for _, row := range []map[string]any{
		{"CampaignId": campaign, "Label": "Second choice", "SortOrder": "60"},
		{"CampaignId": other, "Label": "Other choice", "SortOrder": "50"},
		{"CampaignId": campaign, "Label": "First choice", "SortOrder": "50"},
	} {
		mustCreate(t, f, f.user, "CampaignMemberStatus", row)
	}
	campaigns := queryAs(t, f, f.user, "SELECT Id,Name FROM Campaign ORDER BY Name LIMIT 200")
	found := false
	for _, r := range campaigns.Records {
		if r["Id"] == campaign && r["Name"] == "Conference" {
			found = true
		}
	}
	if !found {
		t.Fatal("campaign lookup omitted conference")
	}
	statuses := queryAs(t, f, f.user, "SELECT Label,IsDefault FROM CampaignMemberStatus WHERE CampaignId = '"+campaign+"' ORDER BY SortOrder")
	var choices []string
	for _, r := range statuses.Records {
		switch r["Label"] {
		case "First choice", "Second choice", "Other choice":
			choices = append(choices, r["Label"].(string))
		}
	}
	if len(choices) != 2 || choices[0] != "First choice" || choices[1] != "Second choice" {
		t.Fatal(choices)
	}
}
