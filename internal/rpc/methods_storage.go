package rpc

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/sourcegraph/jsonrpc2"

	"clubmate/pkg/contract"
	"clubmate/pkg/lists"
)

var errNoKV = errors.New("storage not configured")

type storageSetParams struct {
	Key   string          `json:"key"`
	Value json.RawMessage `json:"value"`
}

func (s *Server) storageMethods() map[string]handlerFunc {
	return map[string]handlerFunc{
		"storage.get": method(func(ctx context.Context, p contract.StorageKeyParams) (contract.StorageValue, error) {
			plugin, err := s.storagePlugin(ctx)
			if err != nil {
				return contract.StorageValue{}, err
			}
			value, found, err := s.kv.Get(ctx, plugin, p.Key)
			if err != nil {
				return contract.StorageValue{}, err
			}
			if !found {
				value = json.RawMessage("null")
			}
			return contract.StorageValue{Value: value, Found: found}, nil
		}),
		"storage.set": method(func(ctx context.Context, p storageSetParams) (empty, error) {
			plugin, err := s.storagePlugin(ctx)
			if err != nil {
				return empty{}, err
			}
			return empty{}, s.kv.Set(ctx, plugin, p.Key, p.Value)
		}),
		"storage.delete": method(func(ctx context.Context, p contract.StorageKeyParams) (empty, error) {
			plugin, err := s.storagePlugin(ctx)
			if err != nil {
				return empty{}, err
			}
			return empty{}, s.kv.Delete(ctx, plugin, p.Key)
		}),
		"storage.deletePrefix": method(func(ctx context.Context, p contract.StorageListParams) (empty, error) {
			plugin, err := s.storagePlugin(ctx)
			if err != nil {
				return empty{}, err
			}
			return empty{}, s.kv.DeletePrefix(ctx, plugin, p.Prefix)
		}),
		"storage.list": method(func(ctx context.Context, p contract.StorageListParams) (contract.StorageKeys, error) {
			plugin, err := s.storagePlugin(ctx)
			if err != nil {
				return contract.StorageKeys{}, err
			}
			keys, err := s.kv.List(ctx, plugin, p.Prefix)
			return contract.StorageKeys{Keys: lists.NonNil(keys)}, err
		}),
	}
}

func (s *Server) storagePlugin(ctx context.Context) (string, error) {
	caller := CallerFrom(ctx)
	if !caller.IsPlugin() {
		return "", &jsonrpc2.Error{Code: codeInvalidParams, Message: "storage requires a plugin caller"}
	}
	if s.kv == nil {
		return "", errNoKV
	}
	return caller.PluginID, nil
}
