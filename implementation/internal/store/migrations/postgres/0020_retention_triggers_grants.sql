-- Migration 0020: ledger/refund/reversal triggers/functions (PostgreSQL).
-- h2mp:statement
CREATE OR REPLACE FUNCTION h2mp_wallet_ledger_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'wallet_ledger_entries is append-only'; END; $$;
-- h2mp:statement
CREATE TRIGGER wallet_ledger_no_update BEFORE UPDATE OR DELETE ON wallet_ledger_entries FOR EACH ROW EXECUTE FUNCTION h2mp_wallet_ledger_immutable();
-- h2mp:statement
CREATE OR REPLACE FUNCTION h2mp_refund_amount_valid() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN IF NEW.amount_irr <> (SELECT amount_irr FROM orders WHERE id=NEW.order_id) THEN RAISE EXCEPTION 'refund amount must equal full order amount'; END IF; RETURN NEW; END; $$;
-- h2mp:statement
CREATE TRIGGER refunds_validate_amount_ins BEFORE INSERT ON refunds FOR EACH ROW EXECUTE FUNCTION h2mp_refund_amount_valid();
-- h2mp:statement
CREATE TRIGGER refunds_validate_amount_upd BEFORE UPDATE OF amount_irr,order_id ON refunds FOR EACH ROW EXECUTE FUNCTION h2mp_refund_amount_valid();
-- h2mp:statement
CREATE OR REPLACE FUNCTION h2mp_ledger_reversal_cap() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE prior BIGINT; orig BIGINT;
BEGIN
  IF NEW.reversal_of_entry_id IS NOT NULL THEN
    SELECT COALESCE(SUM(ABS(amount_irr)),0) INTO prior FROM wallet_ledger_entries WHERE reversal_of_entry_id=NEW.reversal_of_entry_id;
    SELECT ABS(amount_irr) INTO orig FROM wallet_ledger_entries WHERE id=NEW.reversal_of_entry_id;
    IF prior + ABS(NEW.amount_irr) > orig THEN RAISE EXCEPTION 'reversal exceeds original ledger amount'; END IF;
  END IF;
  RETURN NEW;
END; $$;
-- h2mp:statement
CREATE TRIGGER ledger_reversal_cap BEFORE INSERT ON wallet_ledger_entries FOR EACH ROW EXECUTE FUNCTION h2mp_ledger_reversal_cap();
