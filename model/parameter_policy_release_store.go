package model

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/relaykit/relayparam"
	hostreasoning "github.com/QuantumNous/new-api/setting/reasoning"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	parameterPolicyOptionPrefix  = "ParameterPolicy."
	parameterPolicyArchivePrefix = parameterPolicyOptionPrefix + "Revision."
	parameterPolicyActivePrefix  = parameterPolicyOptionPrefix + "Active."
)

// Keep the complete active snapshot in one replicated value. Order of option
// delivery does not matter, and a new node never has to join partially loaded
// configuration. Only rollback and persisted retries read the archive.
type parameterPolicyManifest struct {
	Active   *ParameterPolicyRelease `json:"active"`
	Previous []string                `json:"previous,omitempty"`
}

// Each writer holds requestPolicyOptionMutex. Readers can pin a complete immutable
// snapshot without holding any locks during routing, retries and settlement.
var activeParameterPolicies atomic.Pointer[map[string]*ParameterPolicyRelease]

// Native compatibility routes can wrap a request before the token's user ID
// is known. Only retain the provider input while V2 scopes exist.
func HasParameterPolicyReleases() bool {
	active := activeParameterPolicies.Load()
	return active != nil && len(*active) > 0
}

func IsParameterPolicyOption(key string) bool {
	return len(key) >= len(parameterPolicyOptionPrefix) &&
		strings.EqualFold(key[:len(parameterPolicyOptionPrefix)], parameterPolicyOptionPrefix)
}

func parameterPolicyActiveKey(publicModel string, userID int) string {
	return fmt.Sprintf("%s%d.%x", parameterPolicyActivePrefix, userID, sha256.Sum256([]byte(publicModel)))
}

func GetParameterPolicyRelease(publicModel string, userID int) *ParameterPolicyRelease {
	current := activeParameterPolicies.Load()
	if current == nil || len(*current) == 0 {
		return nil
	}
	for name := publicModel; name != ""; {
		if userID > 0 {
			if p := (*current)[parameterPolicyActiveKey(name, userID)]; p != nil {
				return p
			}
		}
		if p := (*current)[parameterPolicyActiveKey(name, 0)]; p != nil {
			return p
		}
		if name != publicModel {
			break
		}
		name = hostreasoning.BaseModelName(publicModel)
		if name == publicModel || name == "" {
			break
		}
		// An exact model option was not part of the base model's review.
		// Keep the complete V1 route until this variant is published too.
		key := modelRequestPolicyKey(publicModel)
		common.OptionMapRWMutex.RLock()
		hasExactPolicy := common.OptionMap[key] != ""
		common.OptionMapRWMutex.RUnlock()
		if hasExactPolicy {
			break
		}
	}
	return nil
}

func parameterPolicyRevision(p ParameterPolicyRelease) (string, error) {
	p.Revision = ""
	body, err := common.Marshal(p)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(body)), nil
}

func (p *ParameterPolicyRelease) validateRevision() error {
	if err := p.Validate(); err != nil {
		return err
	}
	revision, err := parameterPolicyRevision(*p)
	if err != nil || revision != p.Revision {
		return errors.New("invalid parameter policy revision")
	}
	return nil
}

func GetParameterPolicyRevision(revision string) (*ParameterPolicyRelease, error) {
	return loadParameterPolicyRevision(DB, revision)
}

func loadParameterPolicyRevision(tx *gorm.DB, revision string) (*ParameterPolicyRelease, error) {
	if len(revision) != sha256.Size*2 {
		return nil, errors.New("invalid parameter policy revision")
	}
	if _, err := hex.DecodeString(revision); err != nil {
		return nil, errors.New("invalid parameter policy revision")
	}
	var row Option
	if err := tx.Where(&Option{Key: parameterPolicyArchivePrefix + revision}).First(&row).Error; err != nil {
		return nil, err
	}
	var p ParameterPolicyRelease
	data := []byte(row.Value)
	if common.Unmarshal(data, &p) != nil || p.Revision != revision || p.validateConfigJSON(data, &p) != nil {
		return nil, errors.New("invalid archived parameter policy")
	}
	if err := p.validateRevision(); err != nil {
		return nil, err
	}
	return &p, nil
}

func (p *ParameterPolicyRelease) validateConfigJSON(data []byte, target any) error {
	if p.SupportOnlyMedia() {
		return relayparam.ValidateSupportOnlyPolicyConfigJSON(data, target)
	}
	return relayparam.ValidatePolicyConfigJSON(data, target)
}

func decodeParameterPolicyManifest(row Option) (parameterPolicyManifest, error) {
	var manifest parameterPolicyManifest
	if row.Value == "" {
		return manifest, nil
	}
	data := []byte(row.Value)
	if err := common.Unmarshal(data, &manifest); err != nil {
		return manifest, err
	}
	// Parse the fallback list first, but reject a lossy active declaration
	// even if dropping its unknown fields would reproduce the stored digest.
	if err := manifest.Active.validateConfigJSON(data, &manifest); err != nil {
		return manifest, err
	}
	p := manifest.Active
	if p == nil || row.Key != parameterPolicyActiveKey(p.Model.Model, p.UserID) {
		return manifest, errors.New("invalid active parameter policy scope")
	}
	return manifest, p.validateRevision()
}

func reloadParameterPolicyReleases(options []*Option) {
	current := activeParameterPolicies.Load()
	next := make(map[string]*ParameterPolicyRelease)
	for _, row := range options {
		if !strings.HasPrefix(row.Key, parameterPolicyActivePrefix) || row.Value == "" {
			continue
		}
		manifest, err := decodeParameterPolicyManifest(*row)
		if err == nil {
			next[row.Key] = manifest.Active
			continue
		}
		// Retain a known good revision on a failed refresh. On a cold
		// start use the last complete revision of the same scope, or V1.
		common.SysError("invalid parameter policy release: " + row.Key)
		if current != nil && (*current)[row.Key] != nil {
			next[row.Key] = (*current)[row.Key]
			continue
		}
		for _, revision := range slices.Backward(manifest.Previous) {
			p, loadErr := GetParameterPolicyRevision(revision)
			if loadErr == nil && parameterPolicyActiveKey(p.Model.Model, p.UserID) == row.Key {
				next[row.Key] = p
				break
			}
		}
	}
	activeParameterPolicies.Store(&next)
}

// A new release or a rollback becomes visible locally only after the database
// transaction commits. Existing requests keep the old immutable snapshot.
func activateParameterPolicy(key string, p *ParameterPolicyRelease) {
	next := make(map[string]*ParameterPolicyRelease)
	if current := activeParameterPolicies.Load(); current != nil {
		maps.Copy(next, *current)
	}
	if p == nil {
		delete(next, key)
	} else {
		next[key] = p
	}
	activeParameterPolicies.Store(&next)
}

func lockParameterPolicyManifest(tx *gorm.DB, key string) (parameterPolicyManifest, error) {
	// Materialize a row even for the first publication to serialize competing
	// administrators on MySQL/PostgreSQL and acquire SQLite's writer lock.
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&Option{Key: key}).Error; err != nil {
		return parameterPolicyManifest{}, err
	}
	var row Option
	if err := lockForUpdate(tx).Where(&Option{Key: key}).First(&row).Error; err != nil {
		return parameterPolicyManifest{}, err
	}
	return decodeParameterPolicyManifest(row)
}

func (m parameterPolicyManifest) revision() string {
	if m.Active == nil {
		return ""
	}
	return m.Active.Revision
}

func (m parameterPolicyManifest) save(tx *gorm.DB, key string) error {
	var value string
	if m.Active != nil {
		encoded, err := common.Marshal(m)
		if err != nil {
			return err
		}
		value = string(encoded)
	}
	return tx.Model(&Option{}).Where(&Option{Key: key}).Update("value", value).Error
}

// PublishParameterPolicy publishes a complete, reviewed release only if both
// the active revision and the live migration inputs still match the preview.
// It never rewrites any V1 option or channel.
func PublishParameterPolicy(release ParameterPolicyRelease, expectedRevision string) (*ParameterPolicyRelease, error) {
	// A legacy revision can only be reactivated through rollback. Validate
	// every new publication, including programmatic callers, in the new mode.
	if release.MediaMode == "" {
		release.MediaMode = ParameterMediaSupportOnly
	}
	if err := release.Validate(); err != nil {
		return nil, err
	}
	key := parameterPolicyActiveKey(release.Model.Model, release.UserID)
	requestPolicyOptionMutex.Lock()
	defer requestPolicyOptionMutex.Unlock()
	var published *ParameterPolicyRelease
	err := DB.Transaction(func(tx *gorm.DB) error {
		manifest, err := lockParameterPolicyManifest(tx, key)
		if err != nil {
			return err
		}
		sources, err := readParameterPolicySources(tx, release.Model.Model, release.UserID, true)
		if err != nil {
			return err
		}
		if err := sources.ValidateRelease(&release); err != nil {
			return err
		}
		// Pin the actual adapter even when the draft omitted this metadata.
		// A subsequent provider replacement must not inherit its rules.
		release.Channels = maps.Clone(release.Channels)
		for id, channel := range release.Channels {
			channel.ChannelType = sources.Channels[id].ChannelType
			release.Channels[id] = channel
		}
		revision, err := parameterPolicyRevision(release)
		if err != nil {
			return err
		}
		release.Revision = revision
		if manifest.revision() == revision {
			published = manifest.Active
			return nil
		}
		if manifest.revision() != expectedRevision {
			return ErrParameterPolicyConflict
		}
		value, err := common.Marshal(release)
		if err != nil {
			return err
		}
		row := Option{Key: parameterPolicyArchivePrefix + revision, Value: string(value)}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
			return err
		}
		// Read back and verify the immutable archive before pointing live
		// requests at it. This also detaches all maps from the caller.
		published, err = loadParameterPolicyRevision(tx, revision)
		if err != nil {
			return err
		}
		if manifest.Active != nil {
			manifest.Previous = append(manifest.Previous, manifest.Active.Revision)
		}
		manifest.Active = published
		return manifest.save(tx, key)
	})
	if err != nil {
		return nil, err
	}
	activateParameterPolicy(key, published)
	return &release, nil
}

func RollbackParameterPolicy(publicModel string, userID int, expectedRevision string) (string, error) {
	if !validPolicyModelName(publicModel) || userID < 0 || expectedRevision == "" {
		return "", ErrParameterPolicyConflict
	}
	key := parameterPolicyActiveKey(publicModel, userID)
	requestPolicyOptionMutex.Lock()
	defer requestPolicyOptionMutex.Unlock()
	var next *ParameterPolicyRelease
	err := DB.Transaction(func(tx *gorm.DB) error {
		manifest, err := lockParameterPolicyManifest(tx, key)
		if err != nil {
			return err
		}
		if manifest.revision() != expectedRevision {
			return ErrParameterPolicyConflict
		}
		if n := len(manifest.Previous); n > 0 {
			next, err = loadParameterPolicyRevision(tx, manifest.Previous[n-1])
			if err != nil {
				return err
			}
			if next.Model.Model != publicModel || next.UserID != userID {
				return errors.New("invalid rollback scope")
			}
			manifest.Previous = manifest.Previous[:n-1]
		}
		manifest.Active = next
		return manifest.save(tx, key)
	})
	if err != nil {
		return "", err
	}
	activateParameterPolicy(key, next)
	if next == nil {
		return "", nil
	}
	return next.Revision, nil
}
