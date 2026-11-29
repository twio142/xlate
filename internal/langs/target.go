package langs

import "golang.org/x/text/language"

// SelectTarget chooses the target language when --target_lang is auto:
// secondary if source shares primary's base language, otherwise primary.
func SelectTarget(source, primary, secondary language.Tag) language.Tag {
	if SameBase(source, primary) {
		return secondary
	}
	return primary
}
