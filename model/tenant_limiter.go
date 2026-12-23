package model

import (
	"context"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
)

// Tenant rate limits (organization/team/project RPM and TPM) use fixed
// one-minute windows keyed by the window start minute. Redis keeps counters
// shared across nodes; a process-local map keeps single-node deployments
// working without Redis.
const tenantRateTakeScript = `
local count = redis.call('INCR', KEYS[1])
if count == 1 then
  redis.call('EXPIRE', KEYS[1], ARGV[2])
end
local ttl = redis.call('TTL', KEYS[1])
if ttl < 0 then
  redis.call('EXPIRE', KEYS[1], ARGV[2])
end
if count > tonumber(ARGV[1]) then
  return 0
end
return 1
`

const tenantRateAddScript = `
local count = redis.call('INCRBY', KEYS[1], ARGV[1])
if count == tonumber(ARGV[1]) then
  redis.call('EXPIRE', KEYS[1], ARGV[2])
end
local ttl = redis.call('TTL', KEYS[1])
if ttl < 0 then
  redis.call('EXPIRE', KEYS[1], ARGV[2])
end
return count
`

const tenantRateReadScript = `
local value = redis.call('GET', KEYS[1])
if not value then
  return 0
end
return tonumber(value)
`

type tenantWindowEntry struct {
	window int64
	value  int64
}

type tenantWindowCounter struct {
	mu       sync.Mutex
	counters map[string]*tenantWindowEntry
}

func (c *tenantWindowCounter) add(key string, window int64, delta int64) int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.counters == nil {
		c.counters = make(map[string]*tenantWindowEntry)
	}
	entry, ok := c.counters[key]
	if !ok || entry.window != window {
		entry = &tenantWindowEntry{window: window}
		c.counters[key] = entry
	}
	entry.value += delta
	if len(c.counters) > 4096 {
		for existingKey, existing := range c.counters {
			if existing.window != window {
				delete(c.counters, existingKey)
			}
		}
	}
	return entry.value
}

func (c *tenantWindowCounter) get(key string, window int64) int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.counters[key]
	if !ok || entry.window != window {
		return 0
	}
	return entry.value
}

var tenantWindows tenantWindowCounter

const tenantRateWindowTTLSeconds = 120

func tenantRateKey(kind string, scope string, id int, modelName string, window int64) string {
	if modelName == "" {
		return fmt.Sprintf("tenant:%s:%s:%d:%d", kind, scope, id, window)
	}
	return fmt.Sprintf("tenant:%s:%s:%d:%s:%d", kind, scope, id, modelName, window)
}

func tenantReplyInt(value any) (int64, error) {
	switch typed := value.(type) {
	case int64:
		return typed, nil
	case string:
		return strconv.ParseInt(typed, 10, 64)
	case []byte:
		return strconv.ParseInt(string(typed), 10, 64)
	default:
		return 0, fmt.Errorf("unexpected Redis integer reply type %T", value)
	}
}

func tenantRedisAvailable() bool {
	return common.RedisEnabled && common.RDB != nil
}

// TakeTenantRPM counts one request against the current minute window and
// reports whether the configured RPM limit still allows it.
func TakeTenantRPM(scope string, id int, modelName string, limit int) bool {
	if limit <= 0 || id <= 0 {
		return true
	}
	window := time.Now().Unix() / 60
	key := tenantRateKey("rpm", scope, id, modelName, window)
	if tenantRedisAvailable() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		reply, err := common.RDB.Eval(ctx, tenantRateTakeScript, []string{key}, limit, tenantRateWindowTTLSeconds).Result()
		if err == nil {
			allowed, convErr := tenantReplyInt(reply)
			if convErr == nil {
				return allowed == 1
			}
			common.SysLog(common.LogText("unexpected tenant rpm reply: %v", convErr))
		} else {
			common.SysLog(common.LogText("tenant rpm redis error, falling back to memory: %v", err))
		}
	}
	count := tenantWindows.add(key, window, 1)
	return count <= int64(limit)
}

// AddTenantTPM accumulates tokens into the current minute window.
func AddTenantTPM(scope string, id int, modelName string, tokens int64) {
	if tokens <= 0 || id <= 0 {
		return
	}
	window := time.Now().Unix() / 60
	key := tenantRateKey("tpm", scope, id, modelName, window)
	if tenantRedisAvailable() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := common.RDB.Eval(ctx, tenantRateAddScript, []string{key}, tokens, tenantRateWindowTTLSeconds).Err(); err == nil {
			return
		} else {
			common.SysLog(common.LogText("tenant tpm redis error, falling back to memory: %v", err))
		}
	}
	tenantWindows.add(key, window, tokens)
}

// TenantTPMExceeded reports whether the current minute window already reached
// the given TPM limit.
func TenantTPMExceeded(scope string, id int, modelName string, limit int64) bool {
	if limit <= 0 || id <= 0 {
		return false
	}
	window := time.Now().Unix() / 60
	key := tenantRateKey("tpm", scope, id, modelName, window)
	if tenantRedisAvailable() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		reply, err := common.RDB.Eval(ctx, tenantRateReadScript, []string{key}).Result()
		if err == nil {
			used, convErr := tenantReplyInt(reply)
			if convErr == nil {
				return used >= limit
			}
		} else {
			common.SysLog(common.LogText("tenant tpm read redis error, falling back to memory: %v", err))
		}
	}
	return tenantWindows.get(key, window) >= limit
}

// BuildTenantContextForToken loads the organization, team and project rows
// attached to a token without running access checks.
func BuildTenantContextForToken(token *Token) *TenantContext {
	if token == nil || (token.OrganizationId <= 0 && token.TeamId <= 0 && token.ProjectId <= 0) {
		return nil
	}
	tenant := &TenantContext{
		OrganizationId:   token.OrganizationId,
		TeamId:           token.TeamId,
		ProjectId:        token.ProjectId,
		IsServiceAccount: token.UserId == 0,
	}
	if token.TeamId > 0 {
		if team, err := GetTeamById(token.TeamId); err == nil {
			tenant.Team = team
			if team.OrganizationId > 0 {
				tenant.OrganizationId = team.OrganizationId
			}
		}
	}
	if token.ProjectId > 0 {
		if project, err := GetProjectById(token.ProjectId); err == nil {
			tenant.Project = project
			// The project team wins when the token row is inconsistent.
			if tenant.TeamId == 0 {
				tenant.TeamId = project.TeamId
				if team, err := GetTeamById(project.TeamId); err == nil {
					tenant.Team = team
					if team.OrganizationId > 0 {
						tenant.OrganizationId = team.OrganizationId
					}
				}
			}
		}
	}
	if tenant.OrganizationId > 0 {
		if org, err := GetOrganizationById(tenant.OrganizationId); err == nil {
			tenant.Organization = org
		}
	}
	return tenant
}

// RecordUsage accumulates settled spend across the tenant hierarchy and TPM
// usage for the rate limit layer that owns the API key. memberUserId > 0
// accumulates the team member's own spend.
func (t *TenantContext) RecordUsage(quota int64, tokens int64, modelName string, memberUserId int) {
	if t == nil {
		return
	}
	AddTenantSpend(t.OrganizationId, t.TeamId, t.ProjectId, memberUserId, quota)
	if tokens <= 0 {
		return
	}
	layer, id, policy := t.RateLimitScope()
	if policy == nil || id <= 0 {
		return
	}
	if policy.TpmLimit > 0 {
		AddTenantTPM(layer, id, "", tokens)
	}
	if modelName != "" {
		if limit := policy.ModelTpmLimits[modelName]; limit > 0 {
			AddTenantTPM(layer+"-model", id, modelName, tokens)
		}
	}
}
