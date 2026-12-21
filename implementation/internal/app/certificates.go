package app

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

const certificateKeyAADPrefix = "h2mp:certificate:key:v1:"

// CertificateView is public inventory metadata plus verified fields. It never
// includes private key material or encrypted ciphertext.
type CertificateView struct {
	domain.Certificate
	VerificationStatus string `json:"verification_status"`
	RemainingDays      int    `json:"remaining_days"`
	Valid              bool   `json:"valid"`
	KeyMatch           bool   `json:"key_match"`
	AssignedInstance   string `json:"assigned_instance_name,omitempty"`
	VerificationError  string `json:"verification_error,omitempty"`
}

// CertificateImportInput is the write-only import request.
type CertificateImportInput struct {
	Name       string
	CertPEM    string
	KeyPEM     string
	InstanceID *string
	AutoRenew  bool
}

// CertificateGenerateInput requests a platform self-signed certificate.
type CertificateGenerateInput struct {
	Name      string
	SANs      []string
	AutoRenew bool
}

// CertificateAssignmentPreview is the non-mutating assignment impact.
type CertificateAssignmentPreview struct {
	CertificateID      domain.ID `json:"certificate_id"`
	InstanceID         domain.ID `json:"instance_id"`
	InstanceName       string    `json:"instance_name"`
	CurrentGeneration  int64     `json:"current_generation"`
	CurrentFingerprint string    `json:"current_fingerprint,omitempty"`
	NewFingerprint     string    `json:"new_fingerprint"`
	ChangesCertificate bool      `json:"changes_certificate"`
	Compatible         bool      `json:"compatible"`
	RequiresRestart    bool      `json:"requires_restart"`
	Impact             string    `json:"impact"`
	Errors             []string  `json:"errors"`
}

func certificateKeyAAD(tenantID, certID domain.ID) []byte {
	return []byte(certificateKeyAADPrefix + string(tenantID) + ":" + string(certID))
}

func (s *Service) certificateScope(principal *Principal) (domain.TenantScope, error) {
	if principal == nil {
		return domain.TenantScope{}, domain.NewError(domain.ProblemUnauthenticated, "authentication required")
	}
	return domain.NewTenantScope(principal.TenantID)
}

func (s *Service) verifyCertificateRow(ctx context.Context, scope domain.TenantScope, c domain.Certificate) (CertificateView, error) {
	view := CertificateView{Certificate: c, VerificationStatus: "unknown"}
	now := s.now()
	remaining := int(c.NotAfter.Sub(now).Hours() / 24)
	if remaining < 0 {
		remaining = 0
	}
	view.RemainingDays = remaining
	if len(c.KeyCiphertext) == 0 {
		view.VerificationStatus = "invalid"
		view.VerificationError = "private key is not available"
		return view, nil
	}
	keyPEM, err := s.DecryptSecret(c.KeyCiphertext, certificateKeyAAD(scope.TenantID, c.ID))
	if err != nil {
		view.VerificationStatus = "invalid"
		view.VerificationError = "private key could not be decrypted"
		return view, nil
	}
	info, err := core.ValidateCertificateBundle(c.CertPEM, string(keyPEM), c.FingerprintSHA256, nil, now)
	if err != nil {
		view.VerificationStatus = "invalid"
		view.VerificationError = safeCoreError(err)
		return view, nil
	}
	view.Valid = true
	view.KeyMatch = true
	view.KeyAlgorithm = info.KeyAlgorithm
	view.Subject = info.Subject
	view.Issuer = info.Issuer
	view.FingerprintSHA256 = info.FingerprintSHA256
	view.SANs = info.SANs
	view.NotBefore = info.NotBefore
	view.NotAfter = info.NotAfter
	switch {
	case now.After(info.NotAfter):
		view.VerificationStatus = "expired"
	case now.Before(info.NotBefore):
		view.VerificationStatus = "not_yet_valid"
	case info.NotAfter.Sub(now) <= 30*24*time.Hour:
		view.VerificationStatus = "expiring"
	default:
		view.VerificationStatus = "valid"
	}
	if c.InstanceID != nil {
		if instance, err := s.store.Instances().Get(ctx, scope, *c.InstanceID); err == nil {
			view.AssignedInstance = instance.Name
		}
	}
	return view, nil
}

// ListCertificates returns verified inventory (actual cert/key is checked, not
// just DB metadata).
func (s *Service) ListCertificates(ctx context.Context, principal *Principal, filter store.CertificateFilter) ([]CertificateView, error) {
	if err := s.Authorize(ctx, principal, "certificate:read"); err != nil {
		return nil, err
	}
	scope, err := s.certificateScope(principal)
	if err != nil {
		return nil, err
	}
	certs, err := s.store.Certificates().List(ctx, scope, filter)
	if err != nil {
		return nil, err
	}
	out := make([]CertificateView, 0, len(certs))
	for _, c := range certs {
		view, verifyErr := s.verifyCertificateRow(ctx, scope, c)
		if verifyErr != nil {
			return nil, verifyErr
		}
		out = append(out, view)
	}
	return out, nil
}

// GetCertificate returns verified inventory detail.
func (s *Service) GetCertificate(ctx context.Context, principal *Principal, id domain.ID) (CertificateView, error) {
	if err := s.Authorize(ctx, principal, "certificate:read"); err != nil {
		return CertificateView{}, err
	}
	scope, err := s.certificateScope(principal)
	if err != nil {
		return CertificateView{}, err
	}
	c, err := s.store.Certificates().Get(ctx, scope, id)
	if err != nil {
		return CertificateView{}, err
	}
	return s.verifyCertificateRow(ctx, scope, c)
}

func (s *Service) newCertificate(ctx context.Context, scope domain.TenantScope, name string, kind, origin, challenge string, certPEM, keyPEM string, owner *domain.ID) (domain.Certificate, error) {
	now := s.now()
	info, err := core.ValidateCertificateBundle(certPEM, keyPEM, "", nil, now)
	if err != nil {
		return domain.Certificate{}, domain.ValidationError("certificate", "%s", safeCoreError(err))
	}
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 100 || strings.ContainsAny(name, "\x00\r\n") {
		return domain.Certificate{}, domain.ValidationError("name", "name must be 1-100 safe characters")
	}
	id, err := s.nextID()
	if err != nil {
		return domain.Certificate{}, err
	}
	keyCiphertext, err := s.EncryptSecret([]byte(keyPEM), certificateKeyAAD(scope.TenantID, id))
	if err != nil {
		return domain.Certificate{}, domain.NewError(domain.ProblemInternalError, "certificate key encryption failed")
	}
	status := "valid"
	if now.After(info.NotAfter) {
		return domain.Certificate{}, domain.ValidationError("certificate", "certificate is expired")
	}
	if info.NotAfter.Sub(now) <= 30*24*time.Hour {
		status = "expiring"
	}
	c := domain.Certificate{
		ID: id, TenantID: scope.TenantID, Name: name, Kind: kind, Origin: domain.CertificateOrigin(origin),
		InstanceID: owner, Subject: info.Subject, SANs: info.SANs, FingerprintSHA256: info.FingerprintSHA256,
		Serial: info.Serial, Issuer: info.Issuer, NotBefore: info.NotBefore, NotAfter: info.NotAfter,
		CertPEM: info.CertPEM, KeyCiphertext: keyCiphertext, Status: status, Challenge: challenge,
		RenewalStatus: "none", KeyAlgorithm: info.KeyAlgorithm, CreatedAt: now, UpdatedAt: now,
	}
	if err := s.store.Certificates().Create(ctx, scope, c); err != nil {
		if domain.IsCode(err, domain.ProblemConstraintViolation) || domain.IsCode(err, domain.ProblemConflict) {
			return domain.Certificate{}, domain.ConflictError("certificate fingerprint already exists")
		}
		return domain.Certificate{}, err
	}
	return c, nil
}

// ImportCertificate validates and stores operator-provided certificate/key
// material. The private key is write-only and encrypted at rest.
func (s *Service) ImportCertificate(ctx context.Context, principal *Principal, input CertificateImportInput) (CertificateView, error) {
	if err := s.Authorize(ctx, principal, "certificate:write"); err != nil {
		return CertificateView{}, err
	}
	scope, err := s.certificateScope(principal)
	if err != nil {
		return CertificateView{}, err
	}
	var instanceID *domain.ID
	if input.InstanceID != nil && strings.TrimSpace(*input.InstanceID) != "" {
		id, parseErr := domain.ParseID(*input.InstanceID)
		if parseErr != nil {
			return CertificateView{}, domain.ValidationError("instance_id", "invalid instance id")
		}
		if _, err := s.store.Instances().Get(ctx, scope, id); err != nil {
			return CertificateView{}, err
		}
		instanceID = &id
	}
	c, err := s.newCertificate(ctx, scope, input.Name, "self_signed", string(domain.CertificateOriginImported), "http01", input.CertPEM, input.KeyPEM, instanceID)
	if err != nil {
		return CertificateView{}, err
	}
	c.AutoRenew = input.AutoRenew
	_ = s.store.Certificates().Update(ctx, scope, c)
	_, _ = s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
		Action: "certificate.imported", ResourceType: "certificate", ResourceID: stringPtr(string(c.ID)),
		Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
			"name": c.Name, "fingerprint": c.FingerprintSHA256, "sans": c.SANs,
		}),
	})
	return s.verifyCertificateRow(ctx, scope, c)
}

// GenerateCertificate creates a platform self-signed certificate.
func (s *Service) GenerateCertificate(ctx context.Context, principal *Principal, input CertificateGenerateInput) (CertificateView, error) {
	if err := s.Authorize(ctx, principal, "certificate:write"); err != nil {
		return CertificateView{}, err
	}
	scope, err := s.certificateScope(principal)
	if err != nil {
		return CertificateView{}, err
	}
	sans, err := domain.ValidateCertificateSANs(input.SANs)
	if err != nil {
		return CertificateView{}, err
	}
	now := s.now()
	material, err := core.GenerateSelfSigned(sans, now)
	if err != nil {
		return CertificateView{}, domain.ValidationError("certificate", "%s", safeCoreError(err))
	}
	c, err := s.newCertificate(ctx, scope, input.Name, "self_signed", string(domain.CertificateOriginSelfSigned), "http01", material.CertPEM, material.KeyPEM, nil)
	if err != nil {
		return CertificateView{}, err
	}
	_, _ = s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
		Action: "certificate.generated", ResourceType: "certificate", ResourceID: stringPtr(string(c.ID)),
		Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{"name": c.Name, "fingerprint": c.FingerprintSHA256, "sans": c.SANs}),
	})
	return s.verifyCertificateRow(ctx, scope, c)
}

// VerifyCertificate re-parses actual material and updates verification metadata.
func (s *Service) VerifyCertificate(ctx context.Context, principal *Principal, id domain.ID) (CertificateView, error) {
	if err := s.Authorize(ctx, principal, "certificate:read"); err != nil {
		return CertificateView{}, err
	}
	scope, err := s.certificateScope(principal)
	if err != nil {
		return CertificateView{}, err
	}
	c, err := s.store.Certificates().Get(ctx, scope, id)
	if err != nil {
		return CertificateView{}, err
	}
	view, err := s.verifyCertificateRow(ctx, scope, c)
	if err != nil {
		return CertificateView{}, err
	}
	now := s.now()
	c.LastVerifiedAt = &now
	c.UpdatedAt = now
	if view.Valid {
		switch view.VerificationStatus {
		case "expired":
			c.Status = "expired"
		case "expiring":
			c.Status = "expiring"
		default:
			c.Status = "valid"
		}
		c.KeyAlgorithm = view.KeyAlgorithm
	} else {
		c.Status = "failed"
	}
	if err := s.store.Certificates().Update(ctx, scope, c); err != nil {
		return CertificateView{}, err
	}
	return view, nil
}

// DeleteCertificate removes unassigned inventory only. Assigned certificates
// require a safe reassignment/removal workflow.
func (s *Service) DeleteCertificate(ctx context.Context, principal *Principal, id domain.ID) error {
	if err := s.Authorize(ctx, principal, "certificate:write"); err != nil {
		return err
	}
	scope, err := s.certificateScope(principal)
	if err != nil {
		return err
	}
	c, err := s.store.Certificates().Get(ctx, scope, id)
	if err != nil {
		return err
	}
	if c.InstanceID != nil {
		return domain.ConflictError("certificate is assigned to an instance")
	}
	if err := s.store.Certificates().Delete(ctx, scope, id); err != nil {
		return err
	}
	_, _ = s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
		Action: "certificate.deleted", ResourceType: "certificate", ResourceID: stringPtr(string(id)),
		Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{"name": c.Name, "fingerprint": c.FingerprintSHA256}),
	})
	return nil
}

// PreviewCertificateAssignment checks compatibility against the actual instance
// configuration and returns an impact summary without mutating state.
func (s *Service) PreviewCertificateAssignment(ctx context.Context, principal *Principal, certID, instanceID domain.ID) (CertificateAssignmentPreview, error) {
	if err := s.Authorize(ctx, principal, "certificate:read"); err != nil {
		return CertificateAssignmentPreview{}, err
	}
	if err := s.Authorize(ctx, principal, "instance:read"); err != nil {
		return CertificateAssignmentPreview{}, err
	}
	scope, err := s.certificateScope(principal)
	if err != nil {
		return CertificateAssignmentPreview{}, err
	}
	c, err := s.store.Certificates().Get(ctx, scope, certID)
	if err != nil {
		return CertificateAssignmentPreview{}, err
	}
	instance, err := s.store.Instances().Get(ctx, scope, instanceID)
	if err != nil {
		return CertificateAssignmentPreview{}, err
	}
	out := CertificateAssignmentPreview{CertificateID: certID, InstanceID: instanceID, InstanceName: instance.Name, NewFingerprint: c.FingerprintSHA256, Errors: []string{}}
	if c.InstanceID != nil && *c.InstanceID != instanceID {
		out.Errors = append(out.Errors, "certificate is already assigned to another instance")
	}
	doc, activeGeneration, activeFP, err := s.instanceConfigForAssignment(ctx, scope, instance)
	if err != nil {
		out.Errors = append(out.Errors, safeCoreError(err))
		return out, nil
	}
	out.CurrentGeneration = activeGeneration
	out.CurrentFingerprint = activeFP
	view, err := s.verifyCertificateRow(ctx, scope, c)
	if err != nil || !view.Valid {
		out.Errors = append(out.Errors, "certificate/key verification failed")
		return out, nil
	}
	for _, san := range doc.Input.TLS.SANs {
		if err := certificateCoversSAN(c.CertPEM, san); err != nil {
			out.Errors = append(out.Errors, "certificate does not cover required SAN "+san)
		}
	}
	out.Compatible = len(out.Errors) == 0
	out.ChangesCertificate = activeFP != c.FingerprintSHA256
	out.RequiresRestart = false
	out.Impact = "Certificate-only config revision (same rendered config hash) uses the Core mtime hot-reload path; previous certificate/key files are restored if the health check fails."
	return out, nil
}

func (s *Service) instanceConfigForAssignment(ctx context.Context, scope domain.TenantScope, instance domain.HysteriaInstance) (core.ConfigDocument, int64, string, error) {
	var cfg domain.ServerConfiguration
	var err error
	if instance.ActiveConfigID != nil {
		cfg, err = s.store.Configurations().Get(ctx, scope, *instance.ActiveConfigID)
	} else {
		revs, listErr := s.store.Configurations().ListByInstance(ctx, scope, instance.ID)
		if listErr != nil || len(revs) == 0 {
			return core.ConfigDocument{}, 0, "", domain.ConflictError("instance has no configuration revision")
		}
		cfg = revs[0]
		err = nil
	}
	if err != nil {
		return core.ConfigDocument{}, 0, "", err
	}
	doc, err := s.decryptConfigDocument(ctx, scope, cfg)
	if err != nil {
		return core.ConfigDocument{}, 0, "", err
	}
	return doc, cfg.Generation, doc.Certificate.FingerprintSHA256, nil
}

func certificateCoversSAN(certPEM, san string) error {
	block, _ := pem.Decode([]byte(certPEM))
	if block == nil || block.Type != "CERTIFICATE" {
		return domain.ValidationError("certificate", "invalid certificate")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return domain.ValidationError("certificate", "invalid certificate")
	}
	return cert.VerifyHostname(san)
}

// AssignCertificate creates a certificate-only config revision and enqueues the
// existing core.config.apply operation. The private key travels only inside the
// encrypted config document/desired-state response.
func (s *Service) AssignCertificate(ctx context.Context, principal *Principal, certID, instanceID domain.ID, idempotencyKey *string) (domain.OperationTask, error) {
	var zero domain.OperationTask
	if err := s.Authorize(ctx, principal, "certificate:write"); err != nil {
		return zero, err
	}
	if err := s.Authorize(ctx, principal, "instance:config:write"); err != nil {
		return zero, err
	}
	if err := s.Authorize(ctx, principal, "instance:operate"); err != nil {
		return zero, err
	}
	scope, err := s.certificateScope(principal)
	if err != nil {
		return zero, err
	}
	c, err := s.store.Certificates().Get(ctx, scope, certID)
	if err != nil {
		return zero, err
	}
	instance, err := s.store.Instances().Get(ctx, scope, instanceID)
	if err != nil {
		return zero, err
	}
	if instance.Status == domain.InstanceDecommissioned || !instance.Enabled {
		return zero, domain.ConflictError("instance is not enabled")
	}
	doc, _, _, err := s.instanceConfigForAssignment(ctx, scope, instance)
	if err != nil {
		return zero, err
	}
	keyPEM, err := s.DecryptSecret(c.KeyCiphertext, certificateKeyAAD(scope.TenantID, c.ID))
	if err != nil {
		return zero, domain.ConflictError("certificate private key is unavailable")
	}
	info, err := core.ValidateCertificateBundle(c.CertPEM, string(keyPEM), c.FingerprintSHA256, doc.Input.TLS.SANs, s.now())
	if err != nil {
		return zero, domain.ValidationError("certificate", "%s", safeCoreError(err))
	}
	revs, err := s.store.Configurations().ListByInstance(ctx, scope, instanceID)
	if err != nil {
		return zero, err
	}
	generation := int64(1)
	if len(revs) > 0 && revs[0].Generation >= generation {
		generation = revs[0].Generation + 1
	}
	now := s.now()
	newDoc, err := core.GenerateConfigDocumentWithOptions(doc.Input, instance.Name, now, doc.StatsSecret, func() *core.CertificateMaterial {
		m := core.CertificateBundleMaterial(info, string(keyPEM))
		return &m
	}())
	if err != nil {
		return zero, domain.ValidationError("certificate", "%s", safeCoreError(err))
	}
	docJSON, _ := json.Marshal(newDoc)
	aad := instanceConfigAAD(scope.TenantID, instanceID, generation)
	encrypted, err := s.EncryptSecret(docJSON, aad)
	if err != nil {
		return zero, domain.NewError(domain.ProblemInternalError, "config encryption failed")
	}
	configID, err := s.nextID()
	if err != nil {
		return zero, err
	}
	validationJSON, _ := json.Marshal(map[string]any{
		"valid": true, "certificate_fingerprint": info.FingerprintSHA256,
		"certificate_serial": info.Serial, "certificate_not_after": info.NotAfter,
		"certificate_origin": string(c.Origin), "certificate_id": string(c.ID),
	})
	cfg := domain.ServerConfiguration{
		ID: configID, TenantID: scope.TenantID, InstanceID: instanceID, Generation: generation,
		Status: domain.ConfigValidated, ConfigDocument: encrypted, ConfigSHA256: newDoc.ConfigSHA256,
		ValidationResult: string(validationJSON), CreatedBy: principalAdministratorID(principal), CreatedAt: now,
	}
	if err := s.store.Configurations().Create(ctx, scope, cfg); err != nil {
		return zero, err
	}
	task, err := s.ApplyInstanceConfig(ctx, principal, instanceID, generation, idempotencyKey)
	if err != nil {
		_ = s.store.Configurations().UpdateStatus(ctx, scope, configID, domain.ConfigFailed, nil, nil)
		return zero, err
	}
	c.InstanceID = &instanceID
	c.DeployedGeneration = &generation
	c.UpdatedAt = now
	if err := s.store.Certificates().Update(ctx, scope, c); err != nil {
		return zero, err
	}
	_, _ = s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
		Action: "certificate.assigned", ResourceType: "certificate", ResourceID: stringPtr(string(c.ID)),
		Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{
			"instance_id": string(instanceID), "generation": generation, "operation_id": string(task.ID),
			"fingerprint": c.FingerprintSHA256, "certificate_only": doc.ConfigSHA256 == newDoc.ConfigSHA256,
		}),
	})
	return task, nil
}

// RemoveCertificateAssignment clears an un-deployed association; deployed
// material can only be replaced by assigning another certificate or a new
// generated one (safe workflow).
func (s *Service) RemoveCertificateAssignment(ctx context.Context, principal *Principal, certID domain.ID) error {
	if err := s.Authorize(ctx, principal, "certificate:write"); err != nil {
		return err
	}
	scope, err := s.certificateScope(principal)
	if err != nil {
		return err
	}
	c, err := s.store.Certificates().Get(ctx, scope, certID)
	if err != nil {
		return err
	}
	if c.InstanceID == nil {
		return nil
	}
	instance, err := s.store.Instances().Get(ctx, scope, *c.InstanceID)
	if err != nil {
		return err
	}
	if instance.ActiveConfigID != nil {
		cfg, getErr := s.store.Configurations().Get(ctx, scope, *instance.ActiveConfigID)
		if getErr == nil {
			if doc, decErr := s.decryptConfigDocument(ctx, scope, cfg); decErr == nil && doc.Certificate.FingerprintSHA256 == c.FingerprintSHA256 {
				return domain.ConflictError("certificate is deployed; assign another certificate first")
			}
		}
	}
	instanceID := *c.InstanceID
	c.InstanceID = nil
	c.DeployedGeneration = nil
	c.UpdatedAt = s.now()
	if err := s.store.Certificates().Update(ctx, scope, c); err != nil {
		return err
	}
	_, _ = s.AppendAudit(ctx, domain.AuditAppend{
		TenantID: &scope.TenantID, ActorType: principal.ActorType, ActorID: principal.ActorID(),
		Action: "certificate.unassigned", ResourceType: "certificate", ResourceID: stringPtr(string(c.ID)),
		Outcome: domain.AuditSuccess, Metadata: profileAuditMetadata(map[string]any{"instance_id": string(instanceID)}),
	})
	return nil
}
