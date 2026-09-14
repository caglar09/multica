package deployment

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

type ProviderResolver interface {
	Get(string) (Provider, error)
}

type AsyncDispatcher struct {
	Repository Repository
	Workers    int
	Timeout    time.Duration
	sem        chan struct{}
	once       sync.Once
}

// Dispatch persists the intent before starting remote work. The returned row
// is immediately usable by callers; provider_operation_id is filled by the
// worker once the provider accepts the request.
func (d *AsyncDispatcher) Dispatch(ctx context.Context, input CreateOperationInput, request DeploymentRequest, provider Provider) (Operation, bool, error) {
	if d.Repository == nil || provider == nil {
		return Operation{}, false, errors.New("deployment dispatcher is not configured")
	}
	if input.ID == uuid.Nil {
		input.ID = uuid.New()
	}
	if len(input.Request) == 0 {
		input.Request, _ = json.Marshal(request)
	}
	op, created, err := d.Repository.CreateOperation(ctx, input)
	if err != nil || !created {
		return op, created, err
	}
	d.once.Do(func() {
		workers := d.Workers
		if workers <= 0 {
			workers = 4
		}
		d.sem = make(chan struct{}, workers)
	})
	go d.dispatch(op, request, provider)
	return op, true, nil
}

func (d *AsyncDispatcher) dispatch(op Operation, request DeploymentRequest, provider Provider) {
	d.sem <- struct{}{}
	defer func() { <-d.sem }()
	providerCtx := context.Background()
	if d.Timeout > 0 {
		var cancel context.CancelFunc
		providerCtx, cancel = context.WithTimeout(providerCtx, d.Timeout)
		defer cancel()
	}
	remote, err := provider.TriggerDeployment(providerCtx, request)
	next := op
	next.AttemptCount++
	if err != nil {
		next.Status = StatusFailed
		next.LastError = strptr(safeError(err))
	} else {
		next.ProviderOperationID = strptr(remote.ProviderOperationID)
		observed := normalizedStatus(remote.NormalizedStatus, StatusQueued)
		if EvaluateTransition(op.Status, observed).Allowed {
			next.Status = observed
		}
		next.Evidence = RedactEvidence(remote.Evidence)
		if remote.ErrorMessage != "" {
			next.LastError = strptr(RedactEvidenceText(remote.ErrorMessage))
		}
	}
	// The provider timeout must not cancel the durable failure write.
	_, _ = d.Repository.UpdateOperation(context.WithoutCancel(providerCtx), next, op.Revision)
	ScrubBytes(request.Credentials.RawSecret)
}

type EventGateway struct {
	Repository Repository
	Providers  ProviderResolver
	Find       func(context.Context, string, string, string) (Operation, error)
}

type WebhookResult struct {
	Event     Event
	Applied   bool
	Duplicate bool
}

// Handle verifies and normalizes a provider webhook before writing the
// deduplicated event. Provider adapters own vendor signature details.
func (g *EventGateway) Handle(ctx context.Context, workspaceID string, providerName string, secret []byte, headers map[string][]string, body []byte) (WebhookResult, error) {
	if g.Repository == nil || g.Providers == nil || g.Find == nil {
		return WebhookResult{}, errors.New("deployment webhook gateway is not configured")
	}
	p, err := g.Providers.Get(providerName)
	if err != nil {
		return WebhookResult{}, err
	}
	if !p.Capabilities().Webhook {
		return WebhookResult{}, fmt.Errorf("%w: webhook", ErrCapabilityUnsupported)
	}
	event, err := p.ParseWebhook(ctx, WebhookRequest{Headers: headers, RawBody: body, SigningSecret: secret})
	if err != nil {
		return WebhookResult{}, err
	}
	if strings.TrimSpace(event.ProviderOperationID) == "" {
		return WebhookResult{}, errors.New("deployment webhook has no operation id")
	}
	op, err := g.Find(ctx, workspaceID, providerName, event.ProviderOperationID)
	if err != nil {
		return WebhookResult{}, err
	}
	dedupe := strings.TrimSpace(event.ProviderEventID)
	if dedupe == "" {
		h := sha256.Sum256(body)
		dedupe = hex.EncodeToString(h[:])
	}
	decision := EvaluateTransition(op.Status, event.ObservedStatus)
	appendEvent := AppendEventInput{ID: uuid.New(), WorkspaceID: op.WorkspaceID, OperationID: op.ID, Provider: providerName, DedupeKey: dedupe, Kind: event.ProviderEventType, ObservedStatus: &event.ObservedStatus, Payload: RedactEvidence(event.RawPayload), Applied: decision.Allowed || decision.Action == ActionIgnoreIdempotent}
	if event.ProviderEventID != "" {
		appendEvent.ProviderEventID = &event.ProviderEventID
	}
	stored, created, err := g.Repository.AppendEvent(ctx, appendEvent)
	if err != nil {
		return WebhookResult{}, err
	}
	if !created {
		return WebhookResult{Event: stored, Duplicate: true}, nil
	}
	if decision.Allowed {
		next := op
		next.Status = event.ObservedStatus
		next.Evidence = RedactEvidence(event.Evidence)
		_, err = g.Repository.UpdateOperation(ctx, next, op.Revision)
		if err != nil {
			return WebhookResult{}, err
		}
	}
	return WebhookResult{Event: stored, Applied: decision.Allowed}, nil
}

type OperationLister interface {
	ListNonTerminalOperations(context.Context, string) ([]Operation, error)
}

type ReconcileLookup func(context.Context, Operation) (Provider, OperationLookup, error)

type Reconciler struct {
	Repository Repository
	Lister     OperationLister
	Resolve    ReconcileLookup
	Interval   time.Duration
	Backoff    time.Duration
	Deadline   time.Duration
	Now        func() time.Time
}

// Reconcile polls due non-terminal operations once. Call it from the existing
// background scheduler; it deliberately does not own a goroutine or ticker.
func (r *Reconciler) Reconcile(ctx context.Context, workspaceID string) (int, error) {
	if r.Lister == nil || r.Repository == nil || r.Resolve == nil {
		return 0, errors.New("deployment reconciler is not configured")
	}
	now := time.Now
	if r.Now != nil {
		now = r.Now
	}
	ops, err := r.Lister.ListNonTerminalOperations(ctx, workspaceID)
	if err != nil {
		return 0, err
	}
	processed := 0
	for _, op := range ops {
		if op.Status.IsTerminal() || (op.NextAttemptAt != nil && op.NextAttemptAt.After(now())) {
			continue
		}
		if r.Deadline > 0 && now().Sub(op.CreatedAt) >= r.Deadline {
			next := op
			next.Status = StatusFailed
			next.LastError = strptr("deployment reconciliation deadline exceeded")
			if _, err := r.Repository.UpdateOperation(ctx, next, op.Revision); err != nil {
				return processed, err
			}
			processed++
			continue
		}
		provider, lookup, err := r.Resolve(ctx, op)
		if err != nil {
			r.scheduleRetry(ctx, op, now(), err)
			processed++
			continue
		}
		remote, err := provider.GetOperation(ctx, lookup)
		next := op
		if err != nil {
			r.scheduleRetry(ctx, op, now(), err)
			processed++
			continue
		}
		observed := normalizedStatus(remote.NormalizedStatus, op.Status)
		if EvaluateTransition(op.Status, observed).Allowed {
			next.Status = observed
		}
		next.ProviderOperationID = strptr(remote.ProviderOperationID)
		next.Evidence = RedactEvidence(remote.Evidence)
		if remote.ErrorMessage != "" {
			next.LastError = strptr(RedactEvidenceText(remote.ErrorMessage))
		}
		if _, err := r.Repository.UpdateOperation(ctx, next, op.Revision); err != nil {
			return processed, err
		}
		processed++
	}
	return processed, nil
}

func (r *Reconciler) scheduleRetry(ctx context.Context, op Operation, now time.Time, err error) {
	next := op
	next.AttemptCount++
	base := r.Backoff
	if base <= 0 {
		base = time.Second
	}
	delay := base
	for i := int32(1); i < next.AttemptCount && delay < time.Hour; i++ {
		delay *= 2
	}
	next.NextAttemptAt = timeptr(now.Add(delay))
	next.LastError = strptr(safeError(err))
	_, _ = r.Repository.UpdateOperation(ctx, next, op.Revision)
}

func normalizedStatus(value, fallback OperationStatus) OperationStatus {
	switch value {
	case StatusPending, StatusQueued, StatusBuilding, StatusDeploying, StatusReady, StatusSucceeded, StatusFailed, StatusCancelled:
		return value
	case StatusCanceled:
		return StatusCancelled
	default:
		return fallback
	}
}

func safeError(err error) string         { return RedactEvidenceText(fmt.Sprint(err)) }
func strptr(value string) *string        { return &value }
func timeptr(value time.Time) *time.Time { return &value }
