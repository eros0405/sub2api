# 加密内容 JSON 歧义检查快速路径

`openAIEncryptedJSONUnambiguous` 用来确认一段 JSON 没有重复键、编码合法且嵌套不超过 128 层，只有通过检查的请求或错误体才会进入加密内容恢复、409 续接和 WebSocket 历史重放等流程。它在 `internal/service` 中有几十处调用，大请求（10 万 token 以上）每次都要完整扫描一遍。

原实现用 `encoding/json` 的 `Decoder.Token()` 逐个 token 解码，并为每个对象分配一个 map 来查重键。在线上 CPU 采样中，这个函数约占 sub2api 进程 CPU 的 7%。

## 改动

- 原函数改名为 `openAIEncryptedJSONUnambiguousLegacy`，逻辑不变。
- 新的 `openAIEncryptedJSONUnambiguous` 先调用快速路径 `openAIEncryptedJSONUnambiguousFast`。快速路径返回 `true` 就直接通过；返回 `false` 时，交给原函数重新判断。
- 快速路径先跳过字符串扫描嵌套深度，达到 128 层就返回 `false`，然后用标准库 `jsontext.Value.IsValid()` 一次完成校验。不带选项时，它按 RFC 7493 拒绝非法 UTF-8、非法转义（包括单独的代理项）、转义后重复的键（如 `"a"` 与 `"\u0061"`）以及多个顶层值。
- 构建关闭 jsonv2（`GOEXPERIMENT=nojsonv2`）时，快速路径固定返回 `false`，只走原函数。这与 `openai_large_request_json_legacy.go` 的做法一致。

快速路径只会把原函数也接受的输入判为通过，其余输入一律回到原函数，所以对外结果与原实现相同。代价是：原函数会拒绝的输入，现在要先被快速路径扫描一遍，再由原函数扫描。正常请求都能通过检查，这种情况只出现在异常或恶意输入上。

无数据库迁移、无新增配置、无接口变化。

## 测试

`openai_encrypted_json_fast_test.go`（`unit` 标签）：

- `TestOpenAIEncryptedJSONUnambiguousMatchesLegacy`：约 60 个边界用例，包括空输入、尾随内容、重复键与转义后重复的键、非法 UTF-8、单独的代理项、BOM、字符串内的括号，以及 127、128、129 和 20000 层嵌套。每个用例都比较新旧实现的结果，并检查快速路径没有接受原函数拒绝的输入。
- `TestOpenAIEncryptedJSONUnambiguousMatchesLegacyRandomized`：2 万个随机生成的 JSON。键的字符集很小，便于产生重复键，约四分之一会被随机破坏一个字节。
- `TestOpenAIEncryptedJSONUnambiguousSyntheticBodies`：模拟大的 Responses 请求体，确认它们走快速路径。
- `FuzzOpenAIEncryptedJSONUnambiguousMatchesLegacy`：用同一组边界用例作种子做差分 fuzz。
- `BenchmarkOpenAIEncryptedJSONUnambiguous`：在合成请求体上对比新旧实现。

## 当前验证状态

已完成：

- 上面三个 `Test*` 全部通过，`go vet -tags=unit ./internal/service/` 无报错。
- Benchmark（合成请求体，在满载的 8 vCPU 机器上以最低优先级运行，绝对耗时偏高，倍数可参考）：

| 请求体 | 原实现 | 新实现 | 每次分配 |
|---|---|---|---|
| 134 KB | 1.67 ms | 0.38 ms（约 4.4 倍） | 251 KB → 0 |
| 1078 KB | 12.3 ms | 3.55 ms（约 3.5 倍） | 1.9 MB → 5 B |

尚未完成，上线前需要补做：

- 运行 fuzz（例如 `go test -tags=unit ./internal/service/ -run '^$' -fuzz FuzzOpenAIEncryptedJSONUnambiguousMatchesLegacy -fuzztime 10m`）。
- 运行 `internal/service` 的完整单元测试。
- 验证 `GOEXPERIMENT=nojsonv2` 下能编译。

## 预期收益

按 3.5–4.4 倍提速、约 7% 的 CPU 占比推算，大约能省 sub2api 5% 的 CPU，再加上少量 GC 开销。这只是推算，需要上线后对比“CPU 除以请求量”并重新采样确认。
