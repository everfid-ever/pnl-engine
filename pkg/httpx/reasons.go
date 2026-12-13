package httpx

// HTTP 适配层自身的稳定原因码，与业务领域原因分开。
const (
	ReasonRoute            = "ROUTE"
	ReasonBodyBytes        = "BODY_BYTES"
	ReasonRequestCancelled = "REQUEST_CANCELLED"
)
