package task

import (
	"context"
	"errors"

	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/schemadiff"
)

// CompareSchemas reads both schemas of a compare and returns their differences.
func CompareSchemas(
	ctx context.Context, source, target db.CatalogReader, sourceSchema, targetSchema string,
) ([]schemadiff.Difference, error) {
	from, err := schemadiff.ReadSnapshot(ctx, source, sourceSchema)
	if err != nil {
		return nil, err
	}
	to, err := schemadiff.ReadSnapshot(ctx, target, targetSchema)
	if err != nil {
		return nil, err
	}
	return schemadiff.Compare(from, to), nil
}

// WriteCompareScript reads both schemas again and writes the ALTER script that changes the
// source schema to the target. Both servers must be of one engine family.
func WriteCompareScript(
	ctx context.Context, source, target db.Session, sourceSchema, targetSchema string,
) (string, error) {
	family := core.ResolveEngineInfo(source.Describe().Profile.Engine).Family
	if family != core.ResolveEngineInfo(target.Describe().Profile.Engine).Family {
		return "", errors.New("an ALTER script needs two servers of the same engine family")
	}
	from, err := schemadiff.ReadSnapshot(ctx, source, sourceSchema)
	if err != nil {
		return "", err
	}
	to, err := schemadiff.ReadSnapshot(ctx, target, targetSchema)
	if err != nil {
		return "", err
	}
	script, err := schemadiff.WriteScript(ctx, schemadiff.ScriptRequest{
		Source: from, Target: to, Family: family, Dialect: source.Dialect(), TargetCatalog: target,
		SessionSchema: source.Describe().DefaultSchema,
	})
	if err != nil {
		return "", err
	}
	return script.Write(), nil
}
