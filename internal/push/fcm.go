package push

import (
	"context"
	"fmt"
	"maps"

	firebase "firebase.google.com/go/v4"
	"firebase.google.com/go/v4/messaging"
	"google.golang.org/api/option"

	"github.com/theYernar/nuri-backend/internal/domain"
)

type FCMProvider struct {
	client *messaging.Client
}

func NewFCMProvider(ctx context.Context, credentialsFile string) (*FCMProvider, error) {
	app, err := firebase.NewApp(ctx, nil, option.WithCredentialsFile(credentialsFile))
	if err != nil {
		return nil, fmt.Errorf("init firebase app: %w", err)
	}
	client, err := app.Messaging(ctx)
	if err != nil {
		return nil, fmt.Errorf("init fcm client: %w", err)
	}
	return &FCMProvider{client: client}, nil
}

func (p *FCMProvider) Send(ctx context.Context, msg Message) error {
	data := make(map[string]string, len(msg.Data)+2)
	maps.Copy(data, msg.Data)

	fcmMsg := &messaging.Message{
		Token: msg.Token,
		Data:  data,
	}

	switch msg.Platform {
	case domain.PlatformIOS:
		if msg.Title == "" && msg.Body == "" && msg.WidgetSync {
			// Silent background push for widget synchronization without showing an alert.
			fcmMsg.APNS = &messaging.APNSConfig{
				Headers: map[string]string{
					"apns-push-type": "background",
					"apns-priority":  "5",
				},
				Payload: &messaging.APNSPayload{
					Aps: &messaging.Aps{
						ContentAvailable: true,
					},
				},
			}
		} else {
			fcmMsg.Notification = &messaging.Notification{
				Title: msg.Title,
				Body:  msg.Body,
			}
			aps := &messaging.Aps{
				Alert: &messaging.ApsAlert{
					Title: msg.Title,
					Body:  msg.Body,
				},
				Sound:          "default",
				MutableContent: msg.WidgetSync,
				ThreadID:       msg.Tag,
			}
			fcmMsg.APNS = &messaging.APNSConfig{
				Headers: map[string]string{
					"apns-priority": "10",
				},
				Payload: &messaging.APNSPayload{
					Aps: aps,
				},
			}
		}
	case domain.PlatformAndroid:
		if msg.WidgetSync {
			// High-priority data-only FCM wakes the Android background handler so it can
			// download the thumbnail, update the home screen widget, and post a local notification.
			if msg.Title != "" {
				data["title"] = msg.Title
			}
			if msg.Body != "" {
				data["body"] = msg.Body
			}
			fcmMsg.Android = &messaging.AndroidConfig{
				Priority: "high",
			}
		} else {
			fcmMsg.Notification = &messaging.Notification{
				Title: msg.Title,
				Body:  msg.Body,
			}
			androidCfg := &messaging.AndroidConfig{
				Priority: "high",
			}
			if msg.Tag != "" {
				androidCfg.Notification = &messaging.AndroidNotification{
					Tag: msg.Tag,
				}
			}
			fcmMsg.Android = androidCfg
		}
	default:
		fcmMsg.Notification = &messaging.Notification{
			Title: msg.Title,
			Body:  msg.Body,
		}
	}

	_, err := p.client.Send(ctx, fcmMsg)
	if err != nil {
		if messaging.IsUnregistered(err) || messaging.IsInvalidArgument(err) {
			return fmt.Errorf("%w: %v", ErrInvalidToken, err)
		}
		return err
	}
	return nil
}
