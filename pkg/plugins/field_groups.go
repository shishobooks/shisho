package plugins

import "slices"

// fieldGroups lists enricher fields that Shisho applies as one setting. The
// series name and its number reach a Book together, so declaring either
// member lets an enricher set the whole group, and an admin turns the group
// on and off with one switch. Every reader of field settings (the scan,
// Identify's disabled fields, and the settings writes) goes through the
// helpers below so they agree on that rule. The settings page draws its
// switches from a copy in app/utils/pluginFieldGroups.ts, which
// TestFieldGroups_MatchTheFrontend keeps equal to this list.
var fieldGroups = [][]string{
	{"series", "seriesNumber"},
}

// fieldGroup returns the members of field's group, or field alone when it
// belongs to no group.
func fieldGroup(field string) []string {
	for _, group := range fieldGroups {
		if slices.Contains(group, field) {
			return group
		}
	}
	return []string{field}
}

// FieldGroupEnabled reports whether an enricher may set field, given the
// fields it declares and its effective settings (a field missing from
// enabled is on). The field's group must have at least one declared member,
// and every declared member must be on: when saved settings disagree, any
// disabled member turns the group off.
func FieldGroupEnabled(field string, declared []string, enabled map[string]bool) bool {
	anyDeclared := false
	for _, member := range fieldGroup(field) {
		if !slices.Contains(declared, member) {
			continue
		}
		anyDeclared = true
		if on, ok := enabled[member]; ok && !on {
			return false
		}
	}
	return anyDeclared
}

// applyFieldGroups gives every declared field in settings its group's state,
// so a caller listing disabled fields names each member of a disabled group.
func applyFieldGroups(declared []string, settings map[string]bool) {
	grouped := make(map[string]bool, len(declared))
	for _, field := range declared {
		grouped[field] = FieldGroupEnabled(field, declared, settings)
	}
	for field, on := range grouped {
		settings[field] = on
	}
}

// expandFieldGroupWrites returns fields with each requested group written to
// all of its declared members, so switching one member switches the group.
// When a request sets members of one group differently, off wins.
func expandFieldGroupWrites(declared []string, fields map[string]bool) map[string]bool {
	out := make(map[string]bool, len(fields))
	for field, on := range fields {
		out[field] = on
	}
	for _, group := range fieldGroups {
		requested, on := false, true
		for _, member := range group {
			if v, ok := fields[member]; ok {
				requested = true
				on = on && v
			}
		}
		if !requested {
			continue
		}
		for _, member := range group {
			if slices.Contains(declared, member) {
				out[member] = on
			}
		}
	}
	return out
}
