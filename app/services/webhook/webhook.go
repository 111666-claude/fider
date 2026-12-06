package webhook

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/getfider/fider/app"
	"github.com/getfider/fider/app/models/cmd"
	"github.com/getfider/fider/app/models/dto"
	"github.com/getfider/fider/app/models/entity"
	"github.com/getfider/fider/app/models/enum"
	"github.com/getfider/fider/app/models/query"
	"github.com/getfider/fider/app/pkg/bus"
	"github.com/getfider/fider/app/pkg/env"
	"github.com/getfider/fider/app/pkg/errors"
	"github.com/getfider/fider/app/pkg/log"
	"github.com/getfider/fider/app/pkg/rand"
	"github.com/getfider/fider/app/pkg/tpl"
	"github.com/getfider/fider/app/pkg/validate"
	"github.com/getfider/fider/app/pkg/webhook"
)

func init() {
	bus.Register(Service{})
}

type Service struct{}

func (s Service) Name() string {
	return "Webhook"
}

func (s Service) Category() string {
	return "hook"
}

func (s Service) Enabled() bool {
	return true
}

func (s Service) Init() {
	bus.AddHandler(testWebhook)
	bus.AddHandler(triggerWebhooks)
	bus.AddHandler(previewWebhook)
	bus.AddHandler(getWebhookProps)
	bus.AddHandler(replayWebhookDelivery)
	bus.AddHandler(processWebhookDelivery)
}

func testWebhook(ctx context.Context, c *cmd.TestWebhook) error {
	webhook_ := &query.GetWebhook{ID: c.ID}
	err := bus.Dispatch(ctx, webhook_)
	if err != nil {
		return err
	}

	// Test triggers use dummy props and are not tied to a business event:
	// they are not persisted as delivery records and cannot be retried.
	c.Result, err = triggerWebhook(ctx, webhook_.Result, dummyTriggerProps(ctx, webhook_.Result.Type))
	if err != nil {
		return err
	}

	return nil
}

func triggerWebhooks(ctx context.Context, c *cmd.TriggerWebhooks) error {
	webhooks := &query.ListActiveWebhooksByType{Type: c.Type}
	err := bus.Dispatch(ctx, webhooks)
	if err != nil {
		return err
	}

	for _, webhook_ := range webhooks.Result {
		// Persisting the delivery record is best-effort: a database error must
		// not break the business task that triggered the event. The immediate
		// delivery path below is unchanged from the pre-delivery-record
		// behaviour (same render, same request, same success semantics).
		if err = triggerWebhookWithDelivery(ctx, webhook_, c.Props); err != nil {
			return err
		}
	}

	return nil
}

// triggerWebhookWithDelivery renders the request once, snapshots it into a
// durable delivery record and performs the initial attempt synchronously.
// safeDispatch runs a bus.Dispatch but never lets a missing handler or a
// delivery-bookkeeping error break the caller. Delivery persistence is
// best-effort: the actual webhook request must still be attempted even when
// the record cannot be stored.
func safeDispatch(ctx context.Context, msg any) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	return bus.Dispatch(ctx, msg)
}

func triggerWebhookWithDelivery(ctx context.Context, wh *entity.Webhook, props webhook.Props) error {
	tenant := tenantFromContext(ctx)

	delivery := &entity.WebhookDelivery{
		EventID:     newEventID(),
		WebhookID:   wh.ID,
		TenantID:    tenant.ID,
		Type:        wh.Type,
		HttpMethod:  wh.HttpMethod,
		HttpHeaders: wh.HttpHeaders,
		Status:      enum.DeliveryPending,
		Attempts:    0,
		MaxAttempts: env.Config.Webhook.MaxAttempts,
	}

	result, renderErr := renderWebhookRequest(wh, props)
	if renderErr != nil {
		// Render failures have no request to send: persist the diagnostic and
		// let the normal retry/replay machinery handle them.
		delivery.RequestURL = wh.Url
		delivery.LastError = renderErr.Error
		delivery.LastStatusCode = 0
		if err := safeDispatch(ctx, &cmd.InsertWebhookDelivery{Delivery: delivery}); err != nil {
			log.Warnf(ctx, "failed to persist webhook delivery record: @{Error:red}", dto.Props{"Error": err.Error()})
			return nil
		}
		return scheduleNextAttempt(ctx, delivery, renderErr.Message, 0)
	}

	delivery.RequestURL = result.Url
	delivery.RequestContent = result.Content

	if err := safeDispatch(ctx, &cmd.InsertWebhookDelivery{Delivery: delivery}); err != nil {
		// Fall back to the historical behaviour: still attempt the delivery
		// immediately even if its record could not be stored.
		log.Warnf(ctx, "failed to persist webhook delivery record: @{Error:red}", dto.Props{"Error": err.Error()})
		sendWebhookRequest(ctx, wh.HttpMethod, wh.HttpHeaders, result.Url, result.Content)
		return nil
	}

	attempt := sendWebhookRequest(ctx, wh.HttpMethod, wh.HttpHeaders, result.Url, result.Content)
	return applyAttemptOutcome(ctx, delivery, attempt)
}

// processWebhookDelivery performs one attempt of an already-snapshotted
// delivery. It is the single entry point used by scheduler retries and by the
// worker tasks created for claimed deliveries.
func processWebhookDelivery(ctx context.Context, c *cmd.ProcessWebhookDelivery) error {
	delivery := c.Delivery

	// A subscription may have been disabled or deleted between the delivery
	// being claimed and the task running. Deleted subscriptions are gone via
	// ON DELETE CASCADE; disabled ones are caught here. In neither case may the
	// request go out.
	wh := &query.GetWebhook{ID: delivery.WebhookID}
	if err := bus.Dispatch(ctx, wh); err != nil {
		if isNotFound(err) {
			return cancelDelivery(ctx, delivery, "subscription no longer exists")
		}
		return err
	}
	if wh.Result.Status != enum.WebhookEnabled {
		return cancelDelivery(ctx, delivery, "subscription is disabled")
	}

	if c.Replay {
		// Manual replay: re-open the record and give it the full attempt budget.
		delivery.Status = enum.DeliveryPending
		delivery.Attempts = 0
		delivery.MaxAttempts = env.Config.Webhook.MaxAttempts
		delivery.ClearNextAttempt()
	}

	attempt := sendWebhookRequest(ctx, delivery.HttpMethod, delivery.HttpHeaders, delivery.RequestURL, delivery.RequestContent)
	return applyAttemptOutcome(ctx, delivery, attempt)
}

// replayWebhookDelivery re-sends a single stored delivery using its request
// snapshot. It never re-renders templates and never touches posts, comments or
// any other business entity, so it cannot create a new business event.
func replayWebhookDelivery(ctx context.Context, c *cmd.ReplayWebhookDelivery) error {
	wh := &query.GetWebhook{ID: c.WebhookID}
	if err := bus.Dispatch(ctx, wh); err != nil {
		return err
	}
	if wh.Result.Status != enum.WebhookEnabled {
		return fmt.Errorf("webhook #%d is not enabled, enable it before replaying deliveries", wh.Result.ID)
	}

	getDelivery := &query.GetWebhookDeliveryByID{WebhookID: c.WebhookID, ID: c.DeliveryID}
	if err := bus.Dispatch(ctx, getDelivery); err != nil {
		return err
	}
	delivery := getDelivery.Result
	if delivery.Status == enum.DeliverySuccess {
		// Nothing to do: an accepted delivery stays a single accepted event.
		c.Result = delivery
		return nil
	}

	process := &cmd.ProcessWebhookDelivery{Delivery: delivery, Replay: true}
	if err := bus.Dispatch(ctx, process); err != nil {
		return err
	}

	refresh := &query.GetWebhookDeliveryByID{WebhookID: c.WebhookID, ID: delivery.ID}
	if err := bus.Dispatch(ctx, refresh); err != nil {
		return err
	}
	c.Result = refresh.Result
	return nil
}

// applyAttemptOutcome updates the delivery record according to one attempt.
// Replays reset the counters before this runs, so the same state machine
// applies to the initial attempt, scheduler retries and manual replays.
func applyAttemptOutcome(ctx context.Context, delivery *entity.WebhookDelivery, attempt *webhookAttempt) error {
	delivery.Attempts++

	if attempt.success {
		delivery.Status = enum.DeliverySuccess
		delivery.LastStatusCode = attempt.statusCode
		delivery.LastError = ""
		delivery.ClearNextAttempt()
		return persistOutcome(ctx, delivery)
	}

	delivery.LastStatusCode = attempt.statusCode
	delivery.LastError = attempt.redactedError

	if delivery.Attempts >= delivery.MaxAttempts {
		delivery.Status = enum.DeliveryFailed
		delivery.ClearNextAttempt()
		if err := persistOutcome(ctx, delivery); err != nil {
			return err
		}
		if env.Config.Webhook.DisableOnFailure {
			mark := &query.MarkWebhookAsFailed{ID: delivery.WebhookID}
			if err := bus.Dispatch(ctx, mark); err != nil {
				return err
			}
			// The subscription is now disabled: no other pending delivery of
			// this subscription may go out.
			return cancelPending(ctx, delivery.WebhookID)
		}
		return nil
	}

	delivery.Status = enum.DeliveryPending
	next := nextBackoff(delivery.Attempts)
	delivery.SetNextAttempt(next)
	return persistOutcome(ctx, delivery)
}

func scheduleNextAttempt(ctx context.Context, delivery *entity.WebhookDelivery, message string, statusCode int) error {
	delivery.Attempts++
	delivery.LastStatusCode = statusCode
	if delivery.LastError == "" {
		delivery.LastError = message
	}

	if delivery.Attempts >= delivery.MaxAttempts {
		delivery.Status = enum.DeliveryFailed
		delivery.ClearNextAttempt()
		if err := persistOutcome(ctx, delivery); err != nil {
			return err
		}
		if env.Config.Webhook.DisableOnFailure {
			if err := bus.Dispatch(ctx, &query.MarkWebhookAsFailed{ID: delivery.WebhookID}); err != nil {
				return err
			}
			return cancelPending(ctx, delivery.WebhookID)
		}
		return nil
	}

	delivery.Status = enum.DeliveryPending
	next := nextBackoff(delivery.Attempts)
	delivery.SetNextAttempt(next)
	return persistOutcome(ctx, delivery)
}

func persistOutcome(ctx context.Context, delivery *entity.WebhookDelivery) error {
	return safeDispatch(ctx, &cmd.UpdateWebhookDeliveryAfterAttempt{
		EventID:        delivery.EventID,
		Status:         delivery.Status,
		Attempts:       delivery.Attempts,
		LastStatusCode: delivery.LastStatusCode,
		LastError:      delivery.LastError,
		NextAttemptAt:  delivery.NextAttemptTime(),
	})
}

func cancelDelivery(ctx context.Context, delivery *entity.WebhookDelivery, reason string) error {
	delivery.Status = enum.DeliveryCancelled
	delivery.ClearNextAttempt()
	if delivery.LastError == "" {
		delivery.LastError = reason
	}
	return persistOutcome(ctx, delivery)
}

func cancelPending(ctx context.Context, webhookID int) error {
	// The sqlstore cancels pending rows directly as part of the same transaction
	// when the status changes; here we issue the same statement through the
	// dedicated command path used by the scheduler.
	return bus.Dispatch(ctx, &cmd.CancelPendingWebhookDeliveries{WebhookID: webhookID})
}

type renderedRequest struct {
	Url     string
	Content string
}

type renderError struct {
	Message string
	Error   string
}

func renderWebhookRequest(wh *entity.Webhook, props webhook.Props) (*renderedRequest, *renderError) {
	fullName := fmt.Sprintf("%d-%s", wh.ID, wh.Name)

	url, err := executeTemplate(fmt.Sprintf("%s-url", fullName), wh.Url, props)
	if err != nil {
		return nil, &renderError{Message: "Could not parse webhook URL template", Error: err.Error()}
	}
	if msgs := validate.WebhookURL(url); len(msgs) > 0 {
		return nil, &renderError{Message: "Webhook URL targets a blocked address", Error: strings.Join(msgs, "; ")}
	}
	content, err := executeTemplate(fmt.Sprintf("%s-content", fullName), wh.Content, props)
	if err != nil {
		return nil, &renderError{Message: "Could not parse webhook content template", Error: err.Error()}
	}

	return &renderedRequest{Url: url, Content: content}, nil
}

type webhookAttempt struct {
	success       bool
	statusCode    int
	redactedError string
}

// sendWebhookRequest executes the actual HTTP request. Headers are redacted
// only when building the persisted error description; the request itself keeps
// the original values.
func sendWebhookRequest(ctx context.Context, method string, headers entity.HttpHeaders, url, content string) *webhookAttempt {
	httpRequest := &cmd.HTTPRequest{
		URL:       url,
		Body:      strings.NewReader(content),
		Method:    method,
		Headers:   headers,
		BasicAuth: nil,
		// Enforce the SSRF guard at dial time too; the WebhookURL preflight
		// above can be bypassed by DNS rebinding.
		BlockPrivateNetworkTargets: true,
	}

	if err := bus.Dispatch(ctx, httpRequest); err != nil {
		return &webhookAttempt{
			success:       false,
			statusCode:    0,
			redactedError: redactResponse(0, nil, err.Error()),
		}
	}

	if httpRequest.ResponseStatusCode >= http.StatusBadRequest {
		return &webhookAttempt{
			success:       false,
			statusCode:    httpRequest.ResponseStatusCode,
			redactedError: redactResponse(httpRequest.ResponseStatusCode, httpRequest.ResponseBody, ""),
		}
	}

	return &webhookAttempt{
		success:    true,
		statusCode: httpRequest.ResponseStatusCode,
	}
}

func triggerWebhook(ctx context.Context, webhook *entity.Webhook, props webhook.Props) (*dto.WebhookTriggerResult, error) {
	result := &dto.WebhookTriggerResult{Webhook: webhook, Props: props}

	rendered, renderErr := renderWebhookRequest(webhook, props)
	if renderErr != nil {
		return resultWithError(ctx, renderErr.Message, renderErr.Error, result)
	}
	result.Url = rendered.Url
	result.Content = rendered.Content

	attempt := sendWebhookRequest(ctx, webhook.HttpMethod, webhook.HttpHeaders, rendered.Url, rendered.Content)
	result.StatusCode = attempt.statusCode
	if !attempt.success {
		return resultWithError(ctx, "Webhook request failed", attempt.redactedError, result)
	}

	result.Success = true
	log.Infof(ctx, "Webhook #@{ID:yellow} @{Name:blue} finished with @{Code:magenta}", dto.Props{
		"ID":   webhook.ID,
		"Name": webhook.Name,
		"Code": result.StatusCode,
	})
	return result, nil
}

func previewWebhook(ctx context.Context, c *cmd.PreviewWebhook) error {
	c.Result = &dto.WebhookPreviewResult{}
	var err error
	props := dummyTriggerProps(ctx, c.Type)

	c.Result.Url.Value, err = executeTemplate("preview-url", c.Url, props)
	if err != nil {
		c.Result.Url.Message = "Could not parse webhook URL template"
		c.Result.Url.Error = err.Error()
		// Do not propagate error: it's a preview
	}
	c.Result.Content.Value, err = executeTemplate("preview-content", c.Content, props)
	if err != nil {
		c.Result.Content.Message = "Could not parse webhook content template"
		c.Result.Content.Error = err.Error()
		// Do not propagate error: it's a preview
	}

	return nil
}

func executeTemplate(name, text string, props webhook.Props) (string, error) {
	tmpl, err := tpl.GetTextTemplate(name, text)
	if err != nil {
		return "", err
	}

	replacedText, err := tpl.Execute(tmpl, props)
	if err != nil {
		return "", err
	}

	return replacedText, nil
}

func resultWithError(ctx context.Context, message, error string, result *dto.WebhookTriggerResult) (*dto.WebhookTriggerResult, error) {
	result.Success = false
	result.Message = message
	result.Error = error

	log.Warnf(ctx, "@{Message} (ID: @{ID:yellow}, Name: @{Name:blue}): @{Error:red}", dto.Props{
		"Message": message,
		"ID":      result.Webhook.ID,
		"Name":    result.Webhook.Name,
		"Error":   error,
	})

	if env.Config.Webhook.DisableOnFailure {
		webhooks := &query.MarkWebhookAsFailed{ID: result.Webhook.ID}
		err := bus.Dispatch(ctx, webhooks)
		if err != nil {
			return nil, err
		}
	}

	return result, nil
}

func getWebhookProps(ctx context.Context, c *cmd.GetWebhookProps) error {
	c.Result = dummyTriggerProps(ctx, c.Type)
	return nil
}

func newEventID() string {
	return "evt_" + rand.String(26)
}

func tenantFromContext(ctx context.Context) *entity.Tenant {
	tenant, _ := ctx.Value(app.TenantCtxKey).(*entity.Tenant)
	if tenant == nil {
		// Defensive fallback: production callers always carry a tenant, but some
		// unit tests dispatch with a bare context.
		return &entity.Tenant{}
	}
	return tenant
}

func isNotFound(err error) bool {
	return errors.Cause(err) == app.ErrNotFound
}
