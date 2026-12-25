package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

// KeyRotationReport counts envelope-encrypted values validated/rewrapped during
// a master-key rotation run. It never contains key material or plaintext.
type KeyRotationReport struct {
	DryRun               bool  `json:"dry_run"`
	TOTPSecrets          int64 `json:"totp_secrets"`
	CertificateKeys      int64 `json:"certificate_keys"`
	ACMEAccountKeys      int64 `json:"acme_account_keys"`
	DNSProviderSecrets   int64 `json:"dns_provider_secrets"`
	UserCredentialSecret int64 `json:"user_credential_secrets"`
	NotificationSecrets  int64 `json:"notification_channel_secrets"`
	RemoteBackupKeys     int64 `json:"remote_backup_keys"`
	SubscriptionTokens   int64 `json:"subscription_tokens"`
	InstanceConfigs      int64 `json:"instance_configs"`
	Total                int64 `json:"total"`
}

func (s *Service) rewrapAndVerify(blob, aad []byte, newMaster crypto.MasterKey) ([]byte, error) {
	out, err := s.RewrapSecret(blob, aad, newMaster)
	if err != nil {
		return nil, err
	}
	if _, err := crypto.NewEnvelopeCipher(newMaster).Decrypt(out, aad); err != nil {
		return nil, fmt.Errorf("rewrapped secret verification failed: %w", err)
	}
	return out, nil
}

// RotateMasterKeyData re-wraps every persisted envelope-encrypted value in the
// current database under newMaster. With dryRun=true it only validates that
// every value can be decrypted under the current master and re-wrapped.
// The caller must rotate the master-key file and restart the service/authd
// after a successful non-dry-run rotation.
func (s *Service) RotateMasterKeyData(ctx context.Context, newMaster crypto.MasterKey, dryRun bool) (KeyRotationReport, error) {
	if newMaster.IsZero() {
		return KeyRotationReport{}, domain.ValidationError("new_master_key", "new master key is required")
	}
	if dryRun {
		report, err := s.rotateMasterDataTx(ctx, s.store, newMaster, false)
		report.DryRun = true
		return report, err
	}
	var report KeyRotationReport
	err := s.store.WithTx(ctx, func(tx store.Store) error {
		var runErr error
		report, runErr = s.rotateMasterDataTx(ctx, tx, newMaster, true)
		return runErr
	})
	if err != nil {
		return KeyRotationReport{}, err
	}
	return report, nil
}

func (s *Service) rotateMasterDataTx(ctx context.Context, tx store.Store, newMaster crypto.MasterKey, apply bool) (KeyRotationReport, error) {
	var report KeyRotationReport
	now := s.now()
	tenants, err := tx.Tenants().List(ctx)
	if err != nil {
		return report, err
	}
	for _, tenant := range tenants {
		scope, err := domain.NewTenantScope(tenant.ID)
		if err != nil {
			return report, err
		}
		// Administrator TOTP secrets.
		admins, err := tx.Administrators().List(ctx, scope)
		if err != nil {
			return report, err
		}
		for i := range admins {
			admin := admins[i]
			if len(admin.TOTPSecretCiphertext) == 0 {
				continue
			}
			aad := SecretAAD(admin.TenantID, admin.ID, "totp_secret")
			blob, err := s.rewrapAndVerify(admin.TOTPSecretCiphertext, aad, newMaster)
			if err != nil {
				return report, fmt.Errorf("rotate admin TOTP secret: %w", err)
			}
			if apply {
				admin.TOTPSecretCiphertext = blob
				admin.UpdatedAt = now
				admin.Version++
				if err := tx.Administrators().Update(ctx, scope, admin); err != nil {
					return report, err
				}
			}
			report.TOTPSecrets++
		}
		// Certificate private keys.
		certs, err := tx.Certificates().List(ctx, scope, store.CertificateFilter{Limit: rotationBatchLimit})
		if err != nil {
			return report, err
		}
		if err := ensureRotationBatchComplete("certificates", len(certs)); err != nil {
			return report, err
		}
		for i := range certs {
			cert := certs[i]
			if len(cert.KeyCiphertext) == 0 {
				continue
			}
			aad := certificateKeyAAD(cert.TenantID, cert.ID)
			blob, err := s.rewrapAndVerify(cert.KeyCiphertext, aad, newMaster)
			if err != nil {
				return report, fmt.Errorf("rotate certificate key: %w", err)
			}
			if apply {
				cert.KeyCiphertext = blob
				cert.UpdatedAt = now
				if err := tx.Certificates().Update(ctx, scope, cert); err != nil {
					return report, err
				}
			}
			report.CertificateKeys++
		}
		// ACME account keys.
		accounts, err := tx.ACMEAccounts().List(ctx, scope, rotationBatchLimit)
		if err != nil {
			return report, err
		}
		if err := ensureRotationBatchComplete("ACME accounts", len(accounts)); err != nil {
			return report, err
		}
		for i := range accounts {
			account := accounts[i]
			if len(account.AccountKeyCiphertext) == 0 {
				continue
			}
			aad := acmeAccountKeyAAD(account.TenantID, account.ID)
			blob, err := s.rewrapAndVerify(account.AccountKeyCiphertext, aad, newMaster)
			if err != nil {
				return report, fmt.Errorf("rotate ACME account key: %w", err)
			}
			if apply {
				account.AccountKeyCiphertext = blob
				account.UpdatedAt = now
				if err := tx.ACMEAccounts().Update(ctx, scope, account); err != nil {
					return report, err
				}
			}
			report.ACMEAccountKeys++
		}
		// DNS-01 provider credentials.
		dnsProviders, err := tx.DNSProviders().List(ctx, scope, rotationBatchLimit)
		if err != nil {
			return report, err
		}
		if err := ensureRotationBatchComplete("DNS providers", len(dnsProviders)); err != nil {
			return report, err
		}
		for i := range dnsProviders {
			provider := dnsProviders[i]
			if len(provider.CredentialsCiphertext) == 0 {
				continue
			}
			aad := SecretAAD(provider.TenantID, provider.ID, dnsProviderCredentialField)
			blob, err := s.rewrapAndVerify(provider.CredentialsCiphertext, aad, newMaster)
			if err != nil {
				return report, fmt.Errorf("rotate DNS provider credentials: %w", err)
			}
			if apply {
				provider.CredentialsCiphertext = blob
				provider.UpdatedAt = now
				if err := tx.DNSProviders().Update(ctx, scope, provider); err != nil {
					return report, err
				}
			}
			report.DNSProviderSecrets++
		}
		// Client credentials (active and revoked ciphertext rows).
		users, err := tx.Users().List(ctx, scope, rotationBatchLimit)
		if err != nil {
			return report, err
		}
		if err := ensureRotationBatchComplete("client users", len(users)); err != nil {
			return report, err
		}
		for _, user := range users {
			creds, err := tx.Credentials().ListByUser(ctx, scope, user.ID)
			if err != nil {
				return report, err
			}
			for _, cred := range creds {
				if len(cred.SecretCiphertext) == 0 {
					continue
				}
				aad := SecretAAD(cred.TenantID, cred.ID, "client_credential_secret")
				blob, err := s.rewrapAndVerify(cred.SecretCiphertext, aad, newMaster)
				if err != nil {
					return report, fmt.Errorf("rotate client credential secret: %w", err)
				}
				if apply {
					if err := tx.Credentials().UpdateSecretCiphertext(ctx, scope, cred.ID, blob); err != nil {
						return report, err
					}
				}
				report.UserCredentialSecret++
			}
		}
		// Notification channel webhook secrets.
		channels, err := tx.Notifications().ListChannels(ctx, scope, rotationBatchLimit)
		if err != nil {
			return report, err
		}
		if err := ensureRotationBatchComplete("notification channels", len(channels)); err != nil {
			return report, err
		}
		for i := range channels {
			channel := channels[i]
			if len(channel.SecretCiphertext) == 0 {
				continue
			}
			aad := SecretAAD(channel.TenantID, channel.ID, notificationChannelSecretField)
			blob, err := s.rewrapAndVerify(channel.SecretCiphertext, aad, newMaster)
			if err != nil {
				return report, fmt.Errorf("rotate notification channel secret: %w", err)
			}
			if apply {
				channel.SecretCiphertext = blob
				channel.UpdatedAt = now
				if err := tx.Notifications().UpdateChannel(ctx, scope, channel); err != nil {
					return report, err
				}
			}
			report.NotificationSecrets++
		}
		// Remote node backup wrapped keys (complete set, never a truncated list).
		records, err := tx.RemoteLifecycle().ListAll(ctx, scope, "backup_key")
		if err != nil {
			return report, err
		}
		for _, record := range records {
			var payload struct {
				Ciphertext string `json:"ciphertext"`
			}
			if err := json.Unmarshal([]byte(record.Payload), &payload); err != nil || strings.TrimSpace(payload.Ciphertext) == "" {
				continue
			}
			blob, err := base64.StdEncoding.DecodeString(payload.Ciphertext)
			if err != nil {
				return report, fmt.Errorf("decode remote backup key: %w", err)
			}
			backupID, err := domain.ParseID(record.ID)
			if err != nil {
				return report, err
			}
			aad := s.remoteBackupKeyAAD(record.TenantID, backupID)
			rewrapped, err := s.rewrapAndVerify(blob, aad, newMaster)
			if err != nil {
				return report, fmt.Errorf("rotate remote backup key: %w", err)
			}
			if apply {
				payload.Ciphertext = base64.StdEncoding.EncodeToString(rewrapped)
				raw, _ := json.Marshal(payload)
				record.Payload = string(raw)
				record.UpdatedAt = now
				if err := tx.RemoteLifecycle().Update(ctx, scope, record); err != nil {
					return report, err
				}
			}
			report.RemoteBackupKeys++
		}
		// Recoverable encrypted subscription tokens (Web Panel links).
		subs, err := tx.Subscriptions().List(ctx, scope, store.SubscriptionFilter{Limit: subscriptionRotationBatchLimit})
		if err != nil {
			return report, err
		}
		if len(subs) >= subscriptionRotationBatchLimit {
			return report, domain.NewError(domain.ProblemConstraintViolation,
				fmt.Sprintf("subscriptions reached the master-key rotation batch limit (%d); refusing to rotate partially", subscriptionRotationBatchLimit))
		}
		for _, sub := range subs {
			if len(sub.TokenCiphertext) == 0 {
				continue
			}
			aad := subscriptionTokenAAD(sub.TenantID, sub.ID)
			blob, err := s.rewrapAndVerify(sub.TokenCiphertext, aad, newMaster)
			if err != nil {
				return report, fmt.Errorf("rotate subscription token: %w", err)
			}
			if apply {
				sub.TokenCiphertext = blob
				sub.UpdatedAt = now
				if err := tx.Subscriptions().Update(ctx, scope, sub); err != nil {
					return report, err
				}
			}
			report.SubscriptionTokens++
		}
		// Encrypted instance configuration revisions.
		instances, err := tx.Instances().List(ctx, scope, rotationBatchLimit)
		if err != nil {
			return report, err
		}
		if err := ensureRotationBatchComplete("instances", len(instances)); err != nil {
			return report, err
		}
		for _, instance := range instances {
			configs, err := tx.Configurations().ListByInstance(ctx, scope, instance.ID)
			if err != nil {
				return report, err
			}
			for _, cfg := range configs {
				if len(cfg.ConfigDocument) == 0 {
					continue
				}
				aad := instanceConfigAAD(cfg.TenantID, cfg.InstanceID, cfg.Generation)
				blob, err := s.rewrapAndVerify(cfg.ConfigDocument, aad, newMaster)
				if err != nil {
					return report, fmt.Errorf("rotate instance configuration: %w", err)
				}
				if apply {
					if err := tx.Configurations().UpdateConfigDocument(ctx, scope, cfg.ID, blob); err != nil {
						return report, err
					}
				}
				report.InstanceConfigs++
			}
		}
	}
	report.Total = report.TOTPSecrets + report.CertificateKeys + report.ACMEAccountKeys + report.DNSProviderSecrets +
		report.UserCredentialSecret + report.NotificationSecrets + report.RemoteBackupKeys + report.SubscriptionTokens + report.InstanceConfigs
	return report, nil
}

// rotationBatchLimit is the per-tenant repository list bound used during
// rotation. A full batch is ambiguous (rows may have been truncated by the
// store cap), so rotation fails closed instead of leaving secrets wrapped
// under the old master key.
const rotationBatchLimit = 500
const subscriptionRotationBatchLimit = 200

func ensureRotationBatchComplete(resource string, count int) error {
	if count >= rotationBatchLimit {
		return domain.NewError(domain.ProblemConstraintViolation,
			fmt.Sprintf("%s reached the master-key rotation batch limit (%d); refusing to rotate partially", resource, rotationBatchLimit))
	}
	return nil
}

var _ = time.Now
