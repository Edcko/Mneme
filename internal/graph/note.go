package graph

import "strings"

// privateNoteSeparator parts the topic that opens the content of a private
// note from its text.
const privateNoteSeparator = ": "

// PrivateNoteContent returns the content of a private note about topic. The
// title of a private memory is a safe line that cannot name the topic, so the
// topic opens the text: the note is still found by it.
func PrivateNoteContent(topic, text string) string {
	return topic + privateNoteSeparator + text
}

// NoteTopic returns what the note d is about: its title, or, for a private
// note, the topic that opens its content, up to the first colon and space. It
// is empty for a private note whose content opens with no topic.
func NoteTopic(d Document) string {
	if !d.Private {
		return d.Title
	}
	topic, _, found := strings.Cut(d.Content, privateNoteSeparator)
	if !found {
		return ""
	}
	return topic
}
