package uicatalog

import "errors"

// Topics a validation error can carry: the guide page that explains what was refused.
const (
	TopicLinks   = "links"
	TopicNotes   = "notes"
	TopicRefresh = "refresh"
)

// ComponentTopic is the topic of an error about one component: its card.
func ComponentTopic(name string) string { return "component/" + name }

type topicError struct {
	topic string
	err   error
}

func (e topicError) Error() string { return e.err.Error() }
func (e topicError) Unwrap() error { return e.err }

// withTopic marks err with topic without changing its text.
func withTopic(topic string, err error) error {
	if err == nil {
		return nil
	}
	return topicError{topic, err}
}

// Topic is the most specific topic err carries, "" when it has none: the innermost mark wins,
// so a bad link inside a list answers "links" and a bad block inside a sheet answers that block's component.
func Topic(err error) string {
	topic := ""
	for ; err != nil; err = errors.Unwrap(err) {
		if t, ok := err.(topicError); ok {
			topic = t.topic
		}
	}
	return topic
}
