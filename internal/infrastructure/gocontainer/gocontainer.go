package gocontainer

import (
	"context"
	"database/sql"

	"github.com/buzyka/imlate/internal/config"
	"github.com/buzyka/imlate/internal/domain/entity"
	"github.com/buzyka/imlate/internal/domain/erp"
	"github.com/buzyka/imlate/internal/domain/provider"
	"github.com/buzyka/imlate/internal/infrastructure/db"
	"github.com/buzyka/imlate/internal/infrastructure/integration/isams"
	"github.com/buzyka/imlate/internal/infrastructure/logging"
	"github.com/buzyka/imlate/internal/infrastructure/repository"
	"github.com/buzyka/imlate/internal/infrastructure/util"
	"github.com/buzyka/imlate/internal/usecase/adminapi"
	firelistview "github.com/buzyka/imlate/internal/usecase/firelist"
	"github.com/buzyka/imlate/internal/usecase/reportaggregator"
	themeview "github.com/buzyka/imlate/internal/usecase/theme"
	"github.com/buzyka/imlate/internal/usecase/tracking"
	"github.com/golobby/container/v3"
	"go.uber.org/zap"
)

type ERPFactory struct {
	f *isams.ClientFactory
}

func (ef *ERPFactory) NewClient(ctx context.Context) (erp.Client, error) {
	return ef.f.NewClient(ctx)
}

func Build(cfg *config.Config) {

	// Timezone setup
	util.SetAppLocal(cfg.APPTimeLocation())

	logger := logging.NewLogger(true)
	connection, err := db.Open(cfg.DatabaseEngine, cfg.DatabaseURL, logger)
	if err != nil {
		panic(err.Error())
	}

	container.MustSingleton(container.Global, func() *config.Config {
		return cfg
	})

	container.MustSingleton(container.Global, func() *zap.SugaredLogger {
		return logger
	})

	container.MustSingleton(container.Global, func() *sql.DB {
		return connection
	})

	container.MustSingleton(container.Global, func() provider.VisitorRepository {
		return &repository.Visitor{
			Connection: connection,
		}
	})

	container.MustSingleton(container.Global, func() provider.VisitorTrackRepository {
		return &repository.VisitorTrack{
			Connection: connection,
		}
	})

	container.MustSingleton(container.Global, func() provider.VisitDailyReportRepository {
		return &repository.VisitDailyReport{
			Connection: connection,
		}
	})

	container.MustSingleton(container.Global, func() erp.Factory {
		f := &isams.ClientFactory{
			BaseURL:      cfg.ISAMSBaseURL,
			ClientID:     cfg.ISAMSAPIClientID,
			ClientSecret: cfg.ISAMSAPIClientSecret,
			Logger:       logger,
		}
		return &ERPFactory{f: f}
	})

	container.MustSingleton(container.Global, func() provider.UserRepository {
		return &repository.UserMySQL{
			Connection: connection,
		}
	})

	container.MustSingleton(container.Global, func() provider.RefreshTokenRepository {
		return &repository.RefreshTokenMySQL{
			Connection: connection,
		}
	})

	container.MustSingleton(container.Global, func() provider.SettingsRepository {
		return &repository.SettingsMySQL{
			Connection: connection,
		}
	})

	container.MustSingleton(container.Global, func() provider.ERPSyncErrorRepository {
		return &repository.ERPSyncErrorMySQL{
			Connection: connection,
		}
	})

	container.MustSingleton(container.Global, func() *tracking.StudentTracker {
		tracker := &tracking.StudentTracker{}
		container.MustFill(container.Global, tracker)
		return tracker
	})

	container.MustSingleton(container.Global, func() *tracking.ERPSync {
		sync := &tracking.ERPSync{}
		container.MustFill(container.Global, sync)
		return sync
	})

	container.MustSingleton(container.Global, func() *themeview.Service {
		svc := &themeview.Service{}
		container.MustFill(container.Global, svc)
		return svc
	})

	container.MustSingleton(container.Global, func() *adminapi.AdminAPI {
		a := &adminapi.AdminAPI{}
		container.MustFill(container.Global, a)
		return a
	})

	// Registered before the fire list service, which is filled eagerly and
	// depends on it. Both the admin controller and the public fire list must
	// get this same instance: the admin writes the switch, the public page
	// reads it.
	container.MustSingleton(container.Global, func() *entity.FireAlarmState {
		return &entity.FireAlarmState{}
	})

	container.MustSingleton(container.Global, func() *firelistview.Service {
		svc := &firelistview.Service{}
		container.MustFill(container.Global, svc)
		return svc
	})

	container.MustSingleton(container.Global, func() *reportaggregator.Aggregator {
		agg := &reportaggregator.Aggregator{}
		container.MustFill(container.Global, agg)
		return agg
	})
}
