package services

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

var ErrEnergyStation = errors.New("station names require a collection member session")

func (s *GarageService) EnergyHistory(ctx Context, itemID uuid.UUID, period garage.EnergyPeriod, cursor uuid.UUID, limit int, includeStations bool) (repo.EnergyPage, error) {
	if err := period.Validate(); err != nil {
		return repo.EnergyPage{}, err
	}
	size, err := usagePageSize(limit)
	if err != nil {
		return repo.EnergyPage{}, err
	}
	return s.repos.Garage.EnergyHistory(ctx, ctx.GID, itemID, period, cursor, size,
		includeStations && !IsWorkloadIdentityAuth(ctx), s.emergencyStop)
}

func (s *GarageService) EnergyEvent(ctx Context, itemID, id uuid.UUID, includeStation bool) (repo.EnergyEventView, error) {
	return s.repos.Garage.EnergyEvent(ctx, ctx.GID, itemID, id, includeStation && !IsWorkloadIdentityAuth(ctx))
}

func (s *GarageService) EnergySources(ctx Context, itemID uuid.UUID, stream garage.EnergyStream, at time.Time) (repo.EnergySources, error) {
	if !stream.Valid() || at.Year() < 1800 || at.Year() > 9999 {
		return repo.EnergySources{}, fmt.Errorf("%w: choose a stream and valid timestamp", garage.ErrEnergyInput)
	}
	return s.repos.Garage.EnergySources(ctx, ctx.GID, itemID, stream, at)
}

func (s *GarageService) SaveEnergy(ctx Context, itemID, id uuid.UUID, in repo.EnergyUpdate, now time.Time) (repo.EnergyEventView, error) {
	if err := in.Validate(id != uuid.Nil); err != nil {
		return repo.EnergyEventView{}, err
	}
	if in.Station != nil && IsWorkloadIdentityAuth(ctx) {
		return repo.EnergyEventView{}, ErrEnergyStation
	}
	in.At = in.At.UTC()
	id, err := s.usageCommand(ctx, now, "energy_save", in.RequestKey, struct {
		ItemID, ID uuid.UUID
		Update     repo.EnergyUpdate
	}{itemID, id, in}, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.ApplyEnergy(ctx, tx, ctx.GID, itemID, id, in, now, func(expense repo.GarageExpenseInput) (uuid.UUID, error) {
			if err := s.applyEnergyPrice(ctx, tx, in.Price, &expense); err != nil {
				return uuid.Nil, err
			}
			return s.ApplyGarageExpense(ctx, tx, ctx.GID, itemID, uuid.Nil, expense, now)
		})
	})
	if err != nil {
		return repo.EnergyEventView{}, err
	}
	return s.repos.Garage.EnergyEvent(ctx, ctx.GID, itemID, id, !IsWorkloadIdentityAuth(ctx))
}

func (s *GarageService) RemoveEnergy(ctx Context, itemID, id uuid.UUID, in repo.EnergyRemoval, now time.Time) error {
	if id == uuid.Nil || in.ExpectedRevision < 1 {
		return repo.ErrServiceRevision
	}
	_, err := s.usageCommand(ctx, now, "energy_remove", in.RequestKey, struct {
		ItemID, ID uuid.UUID
		Removal    repo.EnergyRemoval
	}{itemID, id, in}, func(tx *ent.Tx) (uuid.UUID, error) {
		return s.repos.Garage.RemoveEnergy(ctx, tx, ctx.GID, itemID, id, in, now)
	})
	return err
}

func (s *GarageService) applyEnergyPrice(ctx Context, tx *ent.Tx, in *repo.EnergyPriceInput, out *repo.GarageExpenseInput) error {
	if in == nil {
		return nil
	}
	currency := strings.ToLower(strings.TrimSpace(in.Currency))
	if currency == "" {
		collection, err := tx.Group.Get(ctx, ctx.GID)
		if err != nil {
			return err
		}
		currency = collection.Currency
	}
	exponent, err := s.decimalExponent(currency)
	if err != nil {
		return err
	}
	out.Currency = currency
	if in.Amount != nil {
		minor, err := energyMinorUnits(*in.Amount, exponent)
		if err != nil {
			return err
		}
		out.AmountMinor = &minor
	}
	return nil
}

func energyMinorUnits(value string, exponent int) (int64, error) {
	whole, fraction, dot := strings.Cut(strings.TrimSpace(value), ".")
	inputError := fmt.Errorf("%w: enter a nonnegative amount with at most %d decimal places", garage.ErrEnergyInput, exponent)
	if exponent < 0 || exponent > 8 || whole == "" || len(whole) > 13 ||
		(dot && fraction == "") || len(fraction) > exponent {
		return 0, inputError
	}
	for _, digit := range whole + fraction {
		if digit < '0' || digit > '9' {
			return 0, inputError
		}
	}
	minor, err := strconv.ParseInt(whole+fraction+strings.Repeat("0", exponent-len(fraction)), 10, 64)
	if err != nil || minor > garage.MaxMinorUnits {
		return 0, inputError
	}
	return minor, nil
}
