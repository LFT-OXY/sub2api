//go:build unit

package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type plazaSwitchSettingRepo struct {
	service.SettingRepository
	vals map[string]string
}

func (r plazaSwitchSettingRepo) GetMultiple(context.Context, []string) (map[string]string, error) {
	return r.vals, nil
}

type plazaPricedChannelRepo struct{ service.ChannelRepository }

func (plazaPricedChannelRepo) ListAll(context.Context) ([]service.Channel, error) {
	return []service.Channel{{
		ID: 1, Name: "ch", Status: service.StatusActive, GroupIDs: []int64{10},
		ModelPricing: []service.ChannelModelPricing{{
			Platform: "anthropic", Models: []string{"claude-sonnet"},
			BillingMode: service.BillingModeToken, InputPrice: testPtr(3e-6),
		}},
	}}, nil
}

type plazaActiveGroupRepo struct{ service.GroupRepository }

func (plazaActiveGroupRepo) ListActive(context.Context) ([]service.Group, error) {
	return []service.Group{{ID: 10, Name: "g", Platform: "anthropic", RateMultiplier: 1}}, nil
}

type plazaUserRepo struct{ service.UserRepository }

func (plazaUserRepo) GetByID(_ context.Context, id int64) (*service.User, error) {
	return &service.User{ID: id}, nil
}

type plazaUserSubRepo struct {
	service.UserSubscriptionRepository
}

func (plazaUserSubRepo) ListActiveByUserID(context.Context, int64) ([]service.UserSubscription, error) {
	return nil, nil
}

// 广场关闭时，可用渠道开启且已登录才放行；匿名或两者都关闭仍 404。
func TestModelPlazaHandler_PlazaOffFallsBackToAvailableChannels(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cases := []struct {
		name       string
		channelsOn bool
		authed     bool
		wantCode   int
	}{
		{"channels on, logged in", true, true, http.StatusOK},
		{"channels on, anonymous", true, false, http.StatusNotFound},
		{"channels off, logged in", false, true, http.StatusNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			vals := map[string]string{service.SettingKeyModelPlazaEnabled: "false"}
			if tc.channelsOn {
				vals[service.SettingKeyAvailableChannelsEnabled] = "true"
			}
			h := NewModelPlazaHandler(
				service.NewModelPlazaService(plazaPricedChannelRepo{}, plazaActiveGroupRepo{}, nil, nil, nil),
				service.NewAPIKeyService(nil, plazaUserRepo{}, nil, plazaUserSubRepo{}, nil, nil, &config.Config{}),
				service.NewSettingService(plazaSwitchSettingRepo{vals: vals}, &config.Config{}),
			)
			r := gin.New()
			if tc.authed {
				r.Use(func(c *gin.Context) {
					c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 7})
				})
			}
			r.GET("/api/v1/model-plaza", h.Get)
			w := httptest.NewRecorder()

			r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/model-plaza", nil))

			require.Equal(t, tc.wantCode, w.Code, w.Body.String())
			if tc.wantCode != http.StatusOK {
				return
			}
			var body struct {
				Data modelPlazaResponse `json:"data"`
			}
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
			require.Len(t, body.Data.Groups, 1)
			require.Equal(t, int64(10), body.Data.Groups[0].ID)
		})
	}
}
