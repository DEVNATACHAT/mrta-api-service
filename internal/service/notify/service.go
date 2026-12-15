package notify

import (
	"context"

	"mrta/api-service/internal/models"
	"mrta/api-service/internal/repositories"
	"mrta/api-service/internal/responsex"
)

type Service struct {
	store repositories.Store
}

func NewService(store repositories.Store) *Service {
	return &Service{store: store}
}

func (s *Service) List(ctx context.Context, p models.Principal, lang string, unread *bool, page, pageSize int) ([]models.Notification, int, int, error) {
	recs, total, unreadCount, err := s.store.ListNotifications(ctx, p.Sub, unread, page, pageSize)
	if err != nil {
		return nil, 0, 0, err
	}
	items := make([]models.Notification, 0, len(recs))
	for _, r := range recs {
		items = append(items, r.ToModel(lang))
	}
	return items, total, unreadCount, nil
}

func (s *Service) MarkRead(ctx context.Context, p models.Principal, id string) error {
	found, err := s.store.MarkNotificationRead(ctx, p.Sub, id)
	if err != nil {
		return err
	}
	if !found {
		return responsex.NotFound("ไม่พบการแจ้งเตือนที่ระบุ", "Notification not found")
	}
	return nil
}

func (s *Service) MarkAllRead(ctx context.Context, p models.Principal) (int, error) {
	return s.store.MarkAllNotificationsRead(ctx, p.Sub)
}
