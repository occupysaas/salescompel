package metadata

import "salescompel/internal/fieldtype"

func activityInt(name, label, column string, edit bool) Field {
	f := setupField(name, label, column, fieldtype.Number, 0, true, edit)
	f.Type, f.Digits = "int", 9
	return f
}

func activityChoice(name, label, column string, length int, required, edit bool, def string, values ...string) Field {
	f := setupField(name, label, column, fieldtype.Picklist, length, !required, edit)
	f.PicklistValues = picklist(values...)
	if def != "" {
		f.DefaultValue = def
		for i := range f.PicklistValues {
			f.PicklistValues[i].DefaultValue = f.PicklistValues[i].Value == def
		}
	}
	return f
}

// ActivityObjects defines the standard Task, Event and Note catalog entries.
func ActivityObjects() []Object {
	id := Field{Name: "Id", Column: "id", Options: Options{Kind: fieldtype.Id}}
	common := func() []Field {
		return []Field{id, OwnerField(),
			activityInt("WhoCount", "Who Count", "who_count", false),
			activityInt("WhatCount", "What Count", "what_count", false),
			setupField("Subject", "Subject", "subject", fieldtype.Text, 255, true, true),
			setupLookup("AccountId", "Account ID", "account_id", "Account", "Account", "", "", true, false, false),
			setupField("IsArchived", "Is Archived", "is_archived", fieldtype.Checkbox, 0, true, false),
			setupField("ReminderDateTime", "Reminder Date Time", "reminder_date_time", fieldtype.DateTime, 0, true, true),
			setupField("IsReminderSet", "Is Reminder Set", "is_reminder_set", fieldtype.Checkbox, 0, true, true),
			setupField("IsRecurrence", "Is Recurrence", "is_recurrence", fieldtype.Checkbox, 0, true, true),
			setupField("RecurrenceEndDateOnly", "Recurrence End Date Only", "recurrence_end_date_only", fieldtype.Date, 0, true, true),
			activityChoice("RecurrenceTimeZoneSidKey", "Recurrence Time Zone Sid Key", "recurrence_time_zone_sid_key", 40, false, true, ""),
			activityChoice("RecurrenceType", "Recurrence Type", "recurrence_type", 40, false, true, "", "RecursDaily", "RecursEveryWeekday", "RecursWeekly", "RecursMonthly", "RecursMonthlyNth", "RecursYearly", "RecursYearlyNth"),
			activityInt("RecurrenceInterval", "Recurrence Interval", "recurrence_interval", true),
			activityInt("RecurrenceDayOfWeekMask", "Recurrence Day Of Week Mask", "recurrence_day_of_week_mask", true),
			activityInt("RecurrenceDayOfMonth", "Recurrence Day Of Month", "recurrence_day_of_month", true),
			activityChoice("RecurrenceInstance", "Recurrence Instance", "recurrence_instance", 40, false, true, "", "First", "Second", "Third", "Fourth", "Last"),
			activityChoice("RecurrenceMonthOfYear", "Recurrence Month Of Year", "recurrence_month_of_year", 40, false, true, "", "January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"),
		}
	}
	task := append(common(),
		setupLookup("WhoId", "Name ID", "who_id", "Contact", "Who", "Tasks", "Cascade", true, true, true),
		setupLookup("WhatId", "Related To ID", "what_id", "Account", "What", "Tasks", "Cascade", true, true, true),
		setupField("ActivityDate", "Due Date Only", "activity_date", fieldtype.Date, 0, true, true),
		activityChoice("Status", "Status", "status", 255, true, true, "Not Started", "Not Started", "In Progress", "Completed", "Waiting on someone else", "Deferred"),
		activityChoice("Priority", "Priority", "priority", 20, true, true, "Normal", "High", "Normal", "Low"),
		setupField("IsHighPriority", "Is High Priority", "is_high_priority", fieldtype.Checkbox, 0, true, false),
		setupField("Description", "Comments", "description", fieldtype.LongTextArea, 32000, true, true),
		setupField("IsClosed", "Is Closed", "is_closed", fieldtype.Checkbox, 0, true, false),
		activityInt("CallDurationInSeconds", "Call Duration In Seconds", "call_duration_in_seconds", true),
		activityChoice("CallType", "Call Type", "call_type", 40, false, true, "", "Internal", "Inbound", "Outbound"),
		setupField("CallDisposition", "Call Disposition", "call_disposition", fieldtype.Text, 255, true, true),
		setupField("CallObject", "Call Object", "call_object", fieldtype.Text, 255, true, true),
		setupLookup("RecurrenceActivityId", "Recurrence Activity ID", "recurrence_activity_id", "Task", "RecurrenceActivity", "", "", true, false, false),
		setupField("RecurrenceStartDateOnly", "Recurrence Start Date Only", "recurrence_start_date_only", fieldtype.Date, 0, true, true),
		activityChoice("RecurrenceRegeneratedType", "Recurrence Regenerated Type", "recurrence_regenerated_type", 40, false, true, "", "RecurrenceRegenerateAfterDueDate", "RecurrenceRegenerateAfterToday", "RecurrenceRegenerated"),
		activityChoice("TaskSubtype", "Task Subtype", "task_subtype", 40, false, true, "Task", "Task", "Email", "ListEmail", "Cadence", "Call", "LinkedIn"),
		setupField("CompletedDateTime", "Completed Date Time", "completed_date_time", fieldtype.DateTime, 0, true, false),
	)
	event := append(common(),
		setupLookup("WhoId", "Name ID", "who_id", "Contact", "Who", "Events", "Cascade", true, true, true),
		setupLookup("WhatId", "Related To ID", "what_id", "Account", "What", "Events", "Cascade", true, true, true),
		setupField("Location", "Location", "location", fieldtype.Text, 255, true, true),
		setupField("IsAllDayEvent", "Is All Day Event", "is_all_day_event", fieldtype.Checkbox, 0, true, true),
		setupField("ActivityDateTime", "Activity Date Time", "activity_date_time", fieldtype.DateTime, 0, true, true),
		setupField("ActivityDate", "Date", "activity_date", fieldtype.Date, 0, true, true),
		activityInt("DurationInMinutes", "Duration In Minutes", "duration_in_minutes", true),
		setupField("StartDateTime", "Start Date Time", "start_date_time", fieldtype.DateTime, 0, true, true),
		setupField("EndDateTime", "End Date Time", "end_date_time", fieldtype.DateTime, 0, true, true),
		setupField("EndDate", "End Date", "end_date", fieldtype.Date, 0, true, false),
		setupField("Description", "Description", "description", fieldtype.LongTextArea, 32000, true, true),
		setupField("IsPrivate", "Is Private", "is_private", fieldtype.Checkbox, 0, true, true),
		activityChoice("ShowAs", "Show As", "show_as", 40, false, true, "Busy", "Busy", "OutOfOffice", "Free"),
		setupField("IsChild", "Is Child", "is_child", fieldtype.Checkbox, 0, true, false),
		setupField("IsGroupEvent", "Is Group Event", "is_group_event", fieldtype.Checkbox, 0, true, false),
		activityChoice("GroupEventType", "Group Event Type", "group_event_type", 40, false, false, "0", "0", "1", "2"),
		setupLookup("RecurrenceActivityId", "Recurrence Activity ID", "recurrence_activity_id", "Event", "RecurrenceActivity", "", "", true, false, false),
		setupField("RecurrenceStartDateTime", "Recurrence Start Date Time", "recurrence_start_date_time", fieldtype.DateTime, 0, true, true),
		activityChoice("EventSubtype", "Event Subtype", "event_subtype", 40, false, true, "Event", "Event"),
		setupField("IsRecurrence2Exclusion", "Is Recurrence2 Exclusion", "is_recurrence2_exclusion", fieldtype.Checkbox, 0, true, false),
		setupField("Recurrence2PatternText", "Recurrence2 Pattern Text", "recurrence2_pattern_text", fieldtype.LongTextArea, 32000, true, true),
		setupField("Recurrence2PatternVersion", "Recurrence2 Pattern Version", "recurrence2_pattern_version", fieldtype.Text, 40, true, true),
		setupField("IsRecurrence2", "Is Recurrence2", "is_recurrence2", fieldtype.Checkbox, 0, true, true),
		setupField("IsRecurrence2Exception", "Is Recurrence2 Exception", "is_recurrence2_exception", fieldtype.Checkbox, 0, true, false),
		setupField("Recurrence2PatternStartDate", "Recurrence2 Pattern Start Date", "recurrence2_pattern_start_date", fieldtype.DateTime, 0, true, true),
		setupField("Recurrence2PatternTimeZone", "Recurrence2 Pattern Time Zone", "recurrence2_pattern_time_zone", fieldtype.Text, 255, true, true),
	)
	note := []Field{id,
		setupLookup("ParentId", "Parent ID", "parent_id", "Account", "Parent", "Notes", "Cascade", false, true, true),
		setupField("Title", "Title", "title", fieldtype.Text, 80, false, true),
		setupField("IsPrivate", "Is Private", "is_private", fieldtype.Checkbox, 0, true, true),
		setupField("Body", "Body", "body", fieldtype.LongTextArea, 32000, true, true),
		OwnerField(),
	}
	objects := []Object{
		{Name: "Task", Label: "Task", PluralLabel: "Tasks", Table: "tasks", Prefix: "00T", Fields: task},
		{Name: "Event", Label: "Event", PluralLabel: "Events", Table: "events", Prefix: "00U", Fields: event},
		{Name: "Note", Label: "Note", PluralLabel: "Notes", Table: "notes", Prefix: "002", Fields: note},
	}
	for i := range objects {
		o := &objects[i]
		o.Schema, o.Standard, o.Searchable = "public", true, true
		o.Queryable, o.Createable, o.Updateable, o.Deletable = true, true, true, true
		for j, f := range o.Fields {
			if f.Name == "OwnerId" {
				continue
			}
			f.NameField = f.Name == "Subject" || f.Name == "Title"
			if f.Name == "Subject" {
				f.Type = "combobox"
			}
			o.Fields[j] = Complete(f)
		}
	}
	return objects
}
