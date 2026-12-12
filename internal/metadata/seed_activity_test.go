package metadata

import (
	"slices"
	"strings"
	"testing"
)

func TestActivityDescribe(t *testing.T) {
	s := Snapshot{Objects: StandardObjects()}
	for _, object := range []string{"Task", "Event", "Note"} {
		if _, err := s.Object(object); err != nil {
			t.Error(err)
			continue
		}
		owner, err := s.Field(object, "OwnerId")
		if err != nil || !slices.Equal(owner.ReferenceTo, []string{"User"}) {
			t.Errorf("%s.OwnerId = %v (%v)", object, owner.ReferenceTo, err)
		}
		if object == "Note" {
			continue
		}
		who, err := s.Field(object, "WhoId")
		if err != nil || !slices.Equal(who.ReferenceTo, []string{"Contact", "Lead"}) || who.RelationshipName == nil || *who.RelationshipName != "Who" {
			t.Error(object, who, err)
		}
		account, err := s.Field(object, "AccountId")
		if err != nil || account.Createable || account.Updateable || account.CascadeDelete {
			t.Error(object, account, err)
		}
	}
	for _, row := range [][3]string{{"Task", "Status", "Not Started"}, {"Task", "Priority", "Normal"}, {"Event", "ShowAs", "Busy"}} {
		f, err := s.Field(row[0], row[1])
		if err != nil || f.DefaultValue != row[2] || row[0] == "Task" && (f.Nillable || f.RestrictedPicklist) {
			t.Error(row, f, err)
		}
	}
	for _, choice := range []struct {
		object, field string
		values        []string
	}{
		{"Task", "Status", []string{"Not Started", "In Progress", "Completed", "Waiting on someone else", "Deferred"}},
		{"Task", "Priority", []string{"High", "Normal", "Low"}},
		{"Task", "CallType", []string{"Internal", "Inbound", "Outbound"}},
		{"Task", "TaskSubtype", []string{"Task", "Email", "ListEmail", "Cadence", "Call", "LinkedIn"}},
		{"Event", "ShowAs", []string{"Busy", "OutOfOffice", "Free"}},
		{"Event", "EventSubtype", []string{"Event"}},
	} {
		f, err := s.Field(choice.object, choice.field)
		var values []string
		for _, v := range f.PicklistValues {
			values = append(values, v.Value)
			if !v.Active || v.DefaultValue != (f.DefaultValue == v.Value) {
				t.Errorf("%s.%s value flags: %+v", choice.object, choice.field, v)
			}
		}
		if err != nil || !slices.Equal(values, choice.values) {
			t.Errorf("%s.%s values %v (%v)", choice.object, choice.field, values, err)
		}
	}

}

func TestActivityDescribeFieldTypes(t *testing.T) {
	s := Snapshot{Objects: StandardObjects()}
	common := map[string]string{
		"reference": "WhoId WhatId AccountId OwnerId RecurrenceActivityId",
		"combobox":  "Subject", "textarea": "Description", "date": "ActivityDate RecurrenceEndDateOnly",
		"int":      "WhoCount WhatCount RecurrenceInterval RecurrenceDayOfWeekMask RecurrenceDayOfMonth",
		"boolean":  "IsArchived IsRecurrence IsReminderSet",
		"datetime": "ReminderDateTime",
		"picklist": "RecurrenceTimeZoneSidKey RecurrenceType RecurrenceInstance RecurrenceMonthOfYear",
	}
	check := func(object string, groups map[string]string) {
		for typ, names := range groups {
			for _, name := range strings.Fields(names) {
				f, err := s.Field(object, name)
				if err != nil || f.Type != typ {
					t.Errorf("%s.%s: type %q, want %q (%v)", object, name, f.Type, typ, err)
				}
			}
		}
	}
	for _, name := range []string{"Task", "Event"} {
		check(name, common)
	}
	check("Task", map[string]string{
		"picklist": "Status Priority CallType RecurrenceRegeneratedType TaskSubtype",
		"boolean":  "IsHighPriority IsClosed", "datetime": "CompletedDateTime", "date": "RecurrenceStartDateOnly",
		"int": "CallDurationInSeconds", "string": "CallDisposition CallObject",
	})
	check("Event", map[string]string{
		"string": "Location Recurrence2PatternVersion Recurrence2PatternTimeZone", "picklist": "ShowAs GroupEventType EventSubtype",
		"boolean": "IsAllDayEvent IsPrivate IsChild IsGroupEvent IsRecurrence2Exclusion IsRecurrence2 IsRecurrence2Exception",
		"date":    "EndDate", "int": "DurationInMinutes", "textarea": "Recurrence2PatternText",
		"datetime": "ActivityDateTime StartDateTime EndDateTime RecurrenceStartDateTime Recurrence2PatternStartDate",
	})
	check("Note", map[string]string{"reference": "ParentId OwnerId", "string": "Title", "textarea": "Body", "boolean": "IsPrivate"})
	for _, name := range []string{"Task", "Event", "Note"} {
		check(name, map[string]string{"id": "Id", "boolean": "IsDeleted", "reference": "CreatedById LastModifiedById", "datetime": "CreatedDate LastModifiedDate SystemModstamp"})
	}
}

func TestActivityRelationshipTargets(t *testing.T) {
	s := Snapshot{Objects: StandardObjects()}
	for _, object := range []string{"Task", "Event"} {
		f, _ := s.Field(object, "WhatId")
		want := []string{"Account", "Campaign", "Opportunity", "Product2", "Quote"}
		got := slices.Clone(f.ReferenceTo)
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%s.WhatId = %v", object, got)
		}
		for _, parent := range append(want, "Contact", "Lead") {
			_, link, err := s.ChildRelationship(parent, object+"s")
			name := "WhatId"
			if parent == "Contact" || parent == "Lead" {
				name = "WhoId"
			}
			if err != nil || link.Name != name || !link.CascadeDelete || !NameTraversable(object, link.Name) {
				t.Errorf("%s.%ss = %s (%v)", parent, object, link.Name, err)
			}
		}
	}
	p, err := s.Field("Note", "ParentId")
	if err != nil || p.Nillable || p.RelationshipName == nil || *p.RelationshipName != "Parent" || !p.CascadeDelete {
		t.Fatal(p, err)
	}
	for _, name := range []string{"Account", "Contact", "Lead", "CampaignMember", "OpportunityLineItem"} {
		if !slices.Contains(p.ReferenceTo, name) {
			t.Errorf("missing note parent %s", name)
		}
	}
	for _, name := range []string{"Task", "Event", "Note", "User", "AccountShare", "Attachment", "OpportunityHistory"} {
		if slices.Contains(p.ReferenceTo, name) {
			t.Errorf("unexpected note parent %s", name)
		}
	}
}
