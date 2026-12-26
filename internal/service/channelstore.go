package service

import (
	"context"

	"github.com/w4jnl/vink/internal/domain"
)

// ChannelStore is the channel calls of one level, so that a handler can
// serve a project's channels and an org's alike. Each call checks the
// scope itself.
type ChannelStore struct {
	List       func(ctx context.Context, sc domain.Scope) ([]*domain.Channel, error)
	Get        func(ctx context.Context, sc domain.Scope, id string) (*domain.Channel, error)
	Create     func(ctx context.Context, sc domain.Scope, c *domain.Channel) (*domain.Channel, error)
	Update     func(ctx context.Context, sc domain.Scope, id string, upd *domain.Channel) (*domain.Channel, error)
	SetEnabled func(ctx context.Context, sc domain.Scope, id string, enabled bool) (*domain.Channel, error)
	Delete     func(ctx context.Context, sc domain.Scope, id string) error
	Test       func(ctx context.Context, sc domain.Scope, id string) error
	TestConfig func(ctx context.Context, sc domain.Scope, kind domain.ChannelKind, cfg []byte) error
}

// ProjectChannels are the channels of the scope's project.
func (s *Service) ProjectChannels() ChannelStore {
	return ChannelStore{s.ListChannels, s.Channel, s.CreateChannel, s.UpdateChannel, s.SetChannelEnabled, s.DeleteChannel, s.TestChannel, s.TestChannelConfig}
}

// OrgChannels are the channels of the scope's org.
func (s *Service) OrgChannels() ChannelStore {
	return ChannelStore{s.ListOrgChannels, s.OrgChannel, s.CreateOrgChannel, s.UpdateOrgChannel, s.SetOrgChannelEnabled, s.DeleteOrgChannel, s.TestOrgChannel, s.TestOrgChannelConfig}
}
