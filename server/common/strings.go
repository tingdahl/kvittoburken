package common

const (
	ContentTypeString                = "content-type"
	ContentTypeApplicationJson       = "application/json"
	ContentTypeApplicationProtobuf   = "application/x-protobuf"
	ContentTypeApplicationJavascript = "application/javascript"

	Unauthorized     = "Unauthorized"
	Forbidden        = "Forbidden"
	MethodNotAllowed = "Method not allowed"

	AuthorizationHeader = "Authorization"
	BearerPrefix        = "Bearer "

	NotFoundSuffix               = " not found"
	NotFoundError                = "Not found"
	UserNotFoundError            = "User" + NotFoundSuffix
	CompanyNotFoundError         = "Company" + NotFoundSuffix
	TransactionNotFoundError     = "Transaction" + NotFoundSuffix
	AccountNotFoundError         = "Account" + NotFoundSuffix
	BankAccountNotFoundError     = "Bank account" + NotFoundSuffix
	BankTransactionNotFoundError  = "Bank transaction" + NotFoundSuffix
	FileNotFoundError            = "File" + NotFoundSuffix
	ReceiptNotFoundError         = "Receipt" + NotFoundSuffix

	InternalServerError = "Internal server error"

	FailedToMarshalProtobuf = "Failed to marshal protobuf message"

	InvalidProtobufMessage = "Invalid protobuf message"
	InvalidJsonPayload     = "Invalid JSON payload"
)
