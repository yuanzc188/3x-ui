package service

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/web/runtime"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Keep an older delivery from overwriting a newer edit on the same panel.
var forwardGroupsMu sync.Mutex

func forwardRuleFields(r model.ForwardRule) model.ForwardRule {
	return model.ForwardRule{
		Remark: r.Remark, DestType: r.DestType, DestAddress: r.DestAddress,
		DestPort: r.DestPort, Username: r.Username, Password: r.Password,
		Enable: r.Enable, DomainLimit: r.DomainLimit, Domains: r.Domains, ExpiryTime: r.ExpiryTime,
	}
}

func updateLegacyForward(result *gorm.DB, id int) error {
	if result.Error != nil || result.RowsAffected != 0 {
		return result.Error
	}
	var grouped int64
	if err := database.GetDB().Model(&model.ForwardRule{}).Where("id = ? AND group_key <> ''", id).Count(&grouped).Error; err != nil {
		return err
	}
	if grouped != 0 {
		return errors.New("use the forward group endpoint to change this rule")
	}
	return nil
}

func (s *ForwardService) PendingDeliveries() ([]model.ForwardDelivery, error) {
	var pending []model.ForwardDelivery
	err := database.GetDB().Order("group_key, node_id").Find(&pending).Error
	return pending, err
}

func enqueueForwardDelivery(tx *gorm.DB, key string, nodeID *int) error {
	if nodeID == nil {
		return nil
	}
	return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&model.ForwardDelivery{
		GroupKey: key, NodeID: *nodeID,
	}).Error
}

// SaveGroup replaces the bindings in one database transaction. Remote work is
// recorded in that transaction, including removals, so timeouts can be retried.
func (s *ForwardService) SaveGroup(ctx context.Context, key string, spec model.ForwardGroupSpec) ([]model.ForwardDelivery, error) {
	forwardGroupsMu.Lock()
	defer forwardGroupsMu.Unlock()
	db := database.GetDB()
	err := db.Transaction(func(tx *gorm.DB) error {
		var previous []model.ForwardRule
		if err := tx.Where("group_key = ?", key).Find(&previous).Error; err != nil {
			return err
		}
		if spec.LegacyID != 0 && len(previous) == 0 {
			var legacy model.ForwardRule
			if err := tx.Where("COALESCE(group_key, '') = ''").First(&legacy, spec.LegacyID).Error; err != nil {
				return err
			}
			previous = []model.ForwardRule{legacy}
		}
		existing := make(map[int]model.ForwardRule, len(previous))
		var legacy model.ForwardRule
		for _, rule := range previous {
			if (rule.InheritedDomains == nil) != (spec.InheritedDomains == nil) {
				return errors.New("forward rule is managed by its owning panel")
			}
			if rule.InboundID == 0 {
				legacy = rule
			} else {
				existing[rule.InboundID] = rule
			}
			if err := enqueueForwardDelivery(tx, key, rule.NodeID); err != nil {
				return err
			}
		}
		ids := make([]int, 0, len(spec.Targets))
		seen := make(map[int]bool, len(spec.Targets))
		for _, target := range spec.Targets {
			if !seen[target.ID] {
				ids = append(ids, target.ID)
				seen[target.ID] = true
			}
		}
		var inbounds []model.Inbound
		if len(ids) > 0 {
			if err := tx.Select("id, tag, node_id").Where("id IN ?", ids).Order("id").Find(&inbounds).Error; err != nil {
				return err
			}
			if len(inbounds) != len(ids) {
				return errors.New("one or more selected inbounds no longer exist")
			}
		}
		for _, inbound := range inbounds {
			if inbound.Tag == "" {
				return fmt.Errorf("inbound %d has no tag", inbound.Id)
			}
			rule := forwardRuleFields(spec.Rule)
			rule.GroupKey, rule.InboundID, rule.NodeID = key, inbound.Id, inbound.NodeID
			rule.InboundTag, rule.InheritedDomains = inbound.Tag, spec.InheritedDomains
			old, exists := existing[inbound.Id]
			if legacy.Id != 0 && legacy.InboundTag == inbound.Tag {
				old, exists = legacy, true
				legacy = model.ForwardRule{}
			}
			if exists {
				rule.Id = old.Id
				delete(existing, inbound.Id)
				if err := tx.Model(&rule).Select("*").Omit(forwardCheckColumns...).Updates(&rule).Error; err != nil {
					return err
				}
			} else {
				if err := tx.Create(&rule).Error; err != nil {
					return err
				}
				if !spec.Rule.Enable {
					if err := tx.Model(&rule).UpdateColumn("enable", false).Error; err != nil {
						return err
					}
				}
			}
			if err := enqueueForwardDelivery(tx, key, inbound.NodeID); err != nil {
				return err
			}
		}
		for _, removed := range existing {
			if err := tx.Delete(&model.ForwardRule{}, removed.Id).Error; err != nil {
				return err
			}
		}
		if legacy.Id != 0 {
			return tx.Delete(&model.ForwardRule{}, legacy.Id).Error
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	(&XrayService{}).SetToNeedReconcile()
	return s.deliverGroups(ctx, key), nil
}

func (s *ForwardService) EnableGroup(ctx context.Context, key string, enable bool) ([]model.ForwardDelivery, error) {
	forwardGroupsMu.Lock()
	defer forwardGroupsMu.Unlock()
	db := database.GetDB()
	err := db.Transaction(func(tx *gorm.DB) error {
		var rules []model.ForwardRule
		if err := tx.Where("group_key = ?", key).Find(&rules).Error; err != nil {
			return err
		}
		if len(rules) == 0 {
			return gorm.ErrRecordNotFound
		}
		for _, rule := range rules {
			if rule.InheritedDomains != nil {
				return errors.New("forward rule is managed by its owning panel")
			}
			if err := enqueueForwardDelivery(tx, key, rule.NodeID); err != nil {
				return err
			}
		}
		return tx.Model(&model.ForwardRule{}).Where("group_key = ?", key).Update("enable", enable).Error
	})
	if err != nil {
		return nil, err
	}
	(&XrayService{}).SetToNeedReconcile()
	return s.deliverGroups(ctx, key), nil
}

// QueueGlobalForwardDomains resends rules that inherit the edited whitelist.
func (s *ForwardService) QueueGlobalForwardDomains(ctx context.Context) error {
	forwardGroupsMu.Lock()
	defer forwardGroupsMu.Unlock()
	db := database.GetDB()
	err := db.Transaction(func(tx *gorm.DB) error {
		var rules []model.ForwardRule
		if err := tx.Where("node_id IS NOT NULL AND inherited_domains IS NULL AND domain_limit = ? AND TRIM(domains) = ''", true).Find(&rules).Error; err != nil {
			return err
		}
		for _, rule := range rules {
			if err := enqueueForwardDelivery(tx, rule.GroupKey, rule.NodeID); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		s.deliverGroups(ctx, "")
	}
	return err
}

func (s *ForwardService) RetryDeliveries() {
	if !forwardGroupsMu.TryLock() {
		return
	}
	defer forwardGroupsMu.Unlock()
	s.deliverGroups(context.Background(), "")
}

func (s *ForwardService) deliverGroups(ctx context.Context, key string) []model.ForwardDelivery {
	db := database.GetDB()
	query := db.Model(&model.ForwardDelivery{})
	if key != "" {
		query = query.Where("group_key = ?", key)
	} else {
		query = query.Order("attempted_at, group_key, node_id").Limit(32)
	}
	var pending []model.ForwardDelivery
	if err := query.Find(&pending).Error; err != nil {
		logger.Warning("read pending forward rules:", err)
		return pending
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	ids := make([]int, len(pending))
	for i, item := range pending {
		ids[i] = item.NodeID
	}
	results, panics := fanoutInboundResults(ids, nodeFanoutConcurrency, func(i int) error {
		return s.deliverGroup(ctx, pending[i])
	})
	failed := pending[:0]
	for i, item := range pending {
		where := db.Where("group_key = ? AND node_id = ?", item.GroupKey, item.NodeID)
		err := results[i]
		if panics[i] != nil {
			err = panics[i]
		}
		if err != nil {
			item.Error = err.Error()
			if saveErr := where.Model(&model.ForwardDelivery{}).Updates(map[string]any{"error": item.Error, "attempted_at": time.Now().UnixMilli()}).Error; saveErr != nil {
				logger.Warning("save pending forward delivery:", saveErr)
			}
			failed = append(failed, item)
			continue
		}
		if err := where.Delete(&model.ForwardDelivery{}).Error; err != nil {
			logger.Warning("clear pending forward delivery:", err)
			failed = append(failed, item)
		}
	}
	return failed
}

func forwardRemote(id int) (*runtime.Remote, error) {
	node, err := (&NodeService{}).GetById(id)
	if err != nil {
		return nil, err
	}
	if !node.Enable {
		return nil, fmt.Errorf("node %s is disabled", node.Name)
	}
	manager := runtime.GetManager()
	if manager == nil {
		return nil, errors.New("node runtime unavailable")
	}
	return manager.RemoteFor(node)
}

func (s *ForwardService) deliverGroup(ctx context.Context, item model.ForwardDelivery) error {
	db := database.GetDB()
	remote, err := forwardRemote(item.NodeID)
	if err != nil {
		return err
	}
	var rules []model.ForwardRule
	if err := db.Where("group_key = ? AND node_id = ?", item.GroupKey, item.NodeID).Order("id").Find(&rules).Error; err != nil {
		return err
	}
	domains := ""
	spec := model.ForwardGroupSpec{InheritedDomains: &domains}
	if len(rules) > 0 {
		spec.Rule = forwardRuleFields(rules[0])
		if inherited := rules[0].InheritedDomains; inherited != nil {
			spec.InheritedDomains = inherited
		} else if spec.Rule.DomainLimit && len(splitDomains(spec.Rule.Domains)) == 0 {
			settings, err := s.GetSettings()
			if err != nil {
				return err
			}
			domains = settings.GlobalDomains
		}
		var inbounds []model.Inbound
		ids := make([]int, 0, len(rules))
		for _, bound := range rules {
			ids = append(ids, bound.InboundID)
		}
		if err := db.Select("id, tag").Where("id IN ? AND node_id = ?", ids, item.NodeID).Order("id").Find(&inbounds).Error; err != nil {
			return err
		}
		for _, inbound := range inbounds {
			spec.Targets = append(spec.Targets, model.ForwardTarget{Tag: inbound.Tag})
		}
	}
	return remote.ApplyForwardGroup(ctx, item.GroupKey, spec)
}

// CheckRule performs the probe on the panel that owns the inbound.
func (s *ForwardService) CheckRule(ctx context.Context, rule *model.ForwardRule) error {
	if rule.NodeID == nil {
		settings, err := s.GetSettings()
		if err != nil {
			return err
		}
		checkURL, err := SanitizePublicHTTPURL(settings.CheckUrl, false)
		if err != nil {
			return err
		}
		s.CheckOne(rule, checkURL)
		return nil
	}
	remote, err := forwardRemote(*rule.NodeID)
	if err != nil {
		return err
	}
	var inbound model.Inbound
	if err := database.GetDB().Select("tag").First(&inbound, rule.InboundID).Error; err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	result, err := remote.CheckForwardRule(ctx, rule.GroupKey, inbound.Tag)
	if err != nil {
		return err
	}
	rule.CheckedAt, rule.CheckOK = result.CheckedAt, result.CheckOK
	rule.CheckIP, rule.CheckGeo, rule.CheckMs, rule.CheckErr = result.CheckIP, result.CheckGeo, result.CheckMs, result.CheckErr
	return database.GetDB().Model(rule).Where("group_key = ? AND inbound_id = ?", rule.GroupKey, rule.InboundID).Select(forwardCheckColumns).Updates(rule).Error
}

func (s *ForwardService) GetGroupTarget(key string, inboundID int) (*model.ForwardRule, error) {
	var rule model.ForwardRule
	err := database.GetDB().Where("group_key = ? AND inbound_id = ? AND inherited_domains IS NOT NULL", key, inboundID).First(&rule).Error
	return &rule, err
}
