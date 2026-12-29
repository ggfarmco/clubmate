package people

import (
	"crypto/rand"
	"encoding/json"
	"strings"

	"clubmate/internal/kv"
	"clubmate/pkg/contract"
)

const frozen = "@people.legacy"

// Freeze takes main's credentials and enabled switch out of its automatic
// load path. Keep names, settings and the original computer record intact.
func Freeze(tx *kv.Tx, initial bool) (bool, error) {
	dest := frozen
	if !initial {
		dest = "@people.rollback." + rand.Text()
	}

	result, err := tx.Exec(`UPDATE kv SET plugin=? WHERE
 (plugin='core' AND key GLOB 'device.*') OR
 (plugin='remote' AND (key IN ('devices','enabled') OR key GLOB 'device/*' OR key GLOB 'forget/*') )`, dest)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n > 0, err
}

// Reset removes every way in that the old computer gave: bindings, invitations and requests. The people and their rights stay. A push relay that the
// owner turned off stays off: the new computer must not sign up by itself.
func Reset(tx *kv.Tx) error {
	_, err := tx.Exec(`DELETE FROM kv WHERE NOT `+stayRows+` AND (plugin GLOB '@people.rollback.*' OR plugin IN (?,?) OR (plugin='core' AND key GLOB 'device.*')
 OR (plugin='remote' AND NOT (key='pushRelayMode' AND CAST(value AS TEXT)='"off"')))`, active, frozen)
	return err
}

type oldDevice struct {
	ID         string
	TokenHash  string
	TicketHash string
}

func legacyPairs(tx *kv.Tx, metadata map[string]json.RawMessage) (map[string]contract.DeviceBinding, error) {
	deleted := map[string]bool{}
	if err := tx.Each(frozen, "forget/*", func(k string, _ json.RawMessage) error {
		deleted[strings.TrimPrefix(k, "forget/")] = true
		return nil
	}); err != nil {
		return nil, err
	}
	pairs := map[string]contract.DeviceBinding{}
	add := func(raw json.RawMessage, key string) error {
		var row oldDevice
		if json.Unmarshal(raw, &row) != nil || key != "" && key != "device/"+row.ID {
			return ErrBinding
		}
		if deleted[row.ID] {
			return nil
		}
		if !validID(row.ID) {
			return ErrInvalidDevice
		}
		d, ok := pairs[row.ID]
		if ok && (d.TokenHash != row.TokenHash || d.TicketHash != row.TicketHash) {
			return ErrBinding
		}
		metadata[row.ID] = raw
		pairs[row.ID] = contract.DeviceBinding{Device: row.ID, Person: contract.PersonOwner, TokenHash: row.TokenHash, TicketHash: row.TicketHash, Legacy: true}
		return nil
	}
	var rows []json.RawMessage
	if _, err := tx.Read(frozen, "devices", &rows); err != nil {
		return nil, err
	}
	for _, row := range rows {
		if err := add(row, ""); err != nil {
			return nil, err
		}
	}
	if err := tx.Each(frozen, "device/*", func(k string, raw json.RawMessage) error {
		if deleted[strings.TrimPrefix(k, "device/")] {
			return nil
		}
		return add(raw, k)
	}); err != nil {
		return nil, err
	}
	for id, d := range pairs {
		var known Device
		if ok, err := tx.Read(frozen, devicePrefix+id, &known); err != nil {
			return nil, err
		} else if ok {
			if known.ID != id {
				return nil, ErrBinding
			}
			d.Person, d.PublicKey = known.Person, known.PublicKey
			d.Legacy = len(d.PublicKey) == 0
		}
		if !validPair(d) || d.Person != contract.PersonOwner {
			return nil, ErrBinding
		}
		pairs[id] = d
	}
	return pairs, nil
}

// Import is part of the machine commit. An empty witness is allowed only
// for a fresh machine with no frozen rows.
func Import(tx *kv.Tx, computer string, witness *contract.DeviceBinding) error {
	var exists bool
	if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM kv WHERE plugin=? AND NOT "+stayRows+")", active).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return ErrBinding
	}
	metadata := map[string]json.RawMessage{}
	pairs, err := legacyPairs(tx, metadata)
	if err != nil {
		return err
	}
	if witness == nil && len(pairs) != 0 {
		return ErrBinding
	}
	if witness != nil {
		d, ok := pairs[witness.Device]
		if !ok {
			return ErrBinding
		}
		result, err := proof(d, witness.PublicKey, witness.TokenHash, witness.TicketHash, contract.PinLegacyProof)
		if err != nil {
			return err
		}
		d.PublicKey, d.Legacy = result.PublicKey, false
		pairs[d.Device] = d
	}
	for id, d := range pairs {
		if id == computer {
			return ErrBinding
		}
		d.Operation, d.Generation = rand.Text(), rand.Text()
		var display map[string]json.RawMessage
		if err := json.Unmarshal(metadata[id], &display); err != nil {
			return err
		}
		for k := range display {
			if strings.EqualFold(k, "tokenHash") || strings.EqualFold(k, "ticketHash") {
				delete(display, k)
			}
		}
		display["generation"], _ = json.Marshal(d.Generation)
		if err := tx.Put("remote", "display/"+id, display); err != nil {
			return err
		}
		if err := tx.Put(active, devicePrefix+id, d); err != nil {
			return err
		}
	}
	// Preserve the switch under a name main cannot use. Keep the display
	// metadata separate from the authoritative rows.
	_, err = tx.Exec(`INSERT INTO kv SELECT 'remote','enabled.v3',value FROM kv WHERE plugin=? AND key='enabled'`, frozen)
	if err != nil {
		return err
	}
	if _, err = tx.Exec("DELETE FROM kv WHERE plugin=?", frozen); err != nil {
		return err
	}
	return tx.Put(active, "imported", computer)
}

func Imported(tx *kv.Tx) (string, error) {
	var id string
	ok, err := tx.Read(active, "imported", &id)
	if ok && (err != nil || id == "") {
		return "", ErrBinding
	}
	return id, err
}
