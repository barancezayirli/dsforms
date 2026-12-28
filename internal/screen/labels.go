package screen

// ruleLabels are the words for each check, on the pages and in the file of an organization.
var ruleLabels = map[Check]string{
	CheckMarkup:     "Link markup",
	CheckKeyword:    "Keyword hit",
	CheckSQL:        "SQL probe",
	CheckGibberish:  "Gibberish token",
	CheckURLInName:  "URL in a name field",
	CheckExtraLinks: "Multiple raw URLs",
	CheckRepeatIP:   "Repeat submissions from this IP",
	CheckBlocked:    "Blocked by a filter rule",
	CheckManual:     "Marked as spam by hand",
}

// RuleLabel returns the human-readable name for a spam rule.
func RuleLabel(rule Check) string {
	if label, ok := ruleLabels[rule]; ok {
		return label
	}
	return string(rule)
}
