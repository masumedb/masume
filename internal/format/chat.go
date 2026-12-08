package format

// The sentences of the AI chat.
const (
	ConversationNotLoaded = "cannot load the saved conversation"
	ReplyStopped          = "reply stopped; received text is kept"
	AiChatOff             = "the AI chat is off: switch it on in the settings"
)

// DescribeConversationNotSaved returns the problem of a conversation the store did not keep.
func DescribeConversationNotSaved(problem string) string {
	return "cannot save the conversation: " + problem
}
