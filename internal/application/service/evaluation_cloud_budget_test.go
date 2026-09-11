package service

import (
	"github.com/Tencent/WeKnora/internal/models/modelcall"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestExplicitFreeCloudPriceRequiresCompleteFixedEvidence(t *testing.T) {
	price := modelcall.PriceSnapshot{Version: "official-snapshot", Currency: "CNY", Rates: []modelcall.PriceRate{{Meter: modelcall.MeterEmbeddingToken, UnitNanos: 0, PerUnits: 1000000}, {Meter: modelcall.MeterRequest, UnitNanos: 0, PerUnits: 1}}}
	require.True(t, explicitlyFreeEvaluationPrice(price, "CNY", modelcall.MeterEmbeddingToken))
	require.False(t, explicitlyFreeEvaluationPrice(price, "USD", modelcall.MeterEmbeddingToken))
	for _, invalid := range []modelcall.PriceSnapshot{
		{}, {Currency: "CNY", Rates: price.Rates}, {Version: "v", Currency: "CNY"},
		{Version: "v", Currency: "CNY", Rates: []modelcall.PriceRate{{Meter: modelcall.MeterEmbeddingToken, UnitNanos: 1, PerUnits: 1000000}}},
		{Version: "v", Currency: "CNY", Rates: []modelcall.PriceRate{{Meter: modelcall.MeterEmbeddingToken, PerUnits: 0}}},
		{Version: "v", Currency: "CNY", Rates: append(price.Clone().Rates, price.Rates[0])},
	} {
		require.False(t, explicitlyFreeEvaluationPrice(invalid, "CNY", modelcall.MeterEmbeddingToken))
	}
}

func TestExplicitFreeRerankReservationKeepsFixedModelAndPriceBoundary(t *testing.T) {
	models := evaluationResolvedModels{embedding: &types.Model{ID: "embedding"}, generation: &types.Model{ID: "chat"}, rerank: &types.Model{ID: "rerank"}}
	price := modelcall.PriceSnapshot{Version: "official", Currency: "CNY", Rates: []modelcall.PriceRate{{Meter: modelcall.MeterRequest, PerUnits: 1}, {Meter: modelcall.MeterRerankItem, PerUnits: 1}}}
	require.True(t, explicitlyFreeEvaluationModel(models, "rerank", price, "CNY"))
	for _, id := range []string{"chat", "embedding", "other"} {
		require.False(t, explicitlyFreeEvaluationModel(models, id, price, "CNY"))
	}
	require.False(t, explicitlyFreeEvaluationModel(models, "rerank", price, "USD"))
	missing := price.Clone()
	missing.Rates = missing.Rates[:1]
	require.False(t, explicitlyFreeEvaluationModel(models, "rerank", missing, "CNY"))
	paid := price.Clone()
	paid.Rates[1].UnitNanos = 1
	require.False(t, explicitlyFreeEvaluationModel(models, "rerank", paid, "CNY"))
	models.rerank = nil
	require.False(t, explicitlyFreeEvaluationModel(models, "rerank", price, "CNY"))
}
