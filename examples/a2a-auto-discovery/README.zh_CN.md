[English](README.md) | 中文

# 动态发现 A2A Agent

这个协调者向 LLM 暴露 `discover_agents` 和 `invoke_agent`。它查询 Polaris
AI Agent 目录，为一次根运行保存不透明候选 ID，复核选中的候选，解析一个健康
实例，再发送一次阻塞的 A2A 1.0 请求。

当前目录契约只返回命名空间、服务名、类型和 metadata。在发布契约补齐前，
候选的描述、Skills 和 `agentCardUrl` 保持为空。选中实例仍提供经过校验的
AgentCard 用于 A2A 调用。

## 构建

真实 Polaris 目录集成放在 `polaris_agent_discovery` 构建标签后。根模块
`go.mod` 直接依赖官方 `github.com/polarismesh/polaris-go v1.8.1-0.20261225024342-65bb1dc0bee5`，
该版本包含 polarismesh/polaris-go#301（Agent 发现）、#302（调用监控）、#305
（Agent 目录本地缓存刷新）和 #306（v2 Push 兼容性），并暴露
`NewAgentDiscoveryAPIByContext`。`model.WithAgentDiscoveryToken` 已弃用，传入
调用级凭证会返回 `ErrCodeAPIInvalidArgument`。根模块和
`integration/downstream-consumer` 均使用该官方版本，不使用 `replace`。

下游启用 `polaris_agent_discovery` 时，必须依赖包含 polarismesh/polaris-go#301
的官方版本或更新版本：

```go
require github.com/polarismesh/polaris-go v1.8.1-0.20261225024342-65bb1dc0bee5
```

`integration/downstream-consumer` 会在 CI 中验证直接依赖官方模块。

先在两个终端分别启动 Provider。将 `POLARIS_SERVER` 设为 Polaris 主机，
Provider 的注册地址需能被协调者访问。

```bash
go run ./examples/a2a/provider --server "$POLARIS_SERVER" --port 18191 \
  --namespace go-agent-naming-examples --service billing-refund
go run ./examples/a2a/provider --server "$POLARIS_SERVER" --port 18192 \
  --namespace go-agent-naming-examples --service order-status
```

搜索时使用已注册的服务名，也可以用 `refund` 等服务名关键词。

```bash
go run -tags=polaris_agent_discovery ./examples/a2a-auto-discovery/coordinator \
  --server "$POLARIS_SERVER" \
  --namespace go-agent-naming-examples \
  --service trpc.polaris.examples.coordinator \
  --query "用 billing-refund 说明怎样申请退款"
```

## 配置

```yaml
autoDiscovery:
  enabled: false
  namespaces: []
  maxCandidates: 10
  maxHops: 3
```

`enabled` 默认关闭。`namespaces` 为空时使用当前 Agent 的命名空间，Go
首版会拒绝其他命名空间。`maxCandidates` 范围为 `1..10`，`maxHops` 范围为
`1..5`。

## 静态优先与回退

应用已经选中静态目标时，用 `WithStaticTargetMatcher` 配合 `ToolFilter`
隐藏两个工具，同一运行中的直接工具调用和懒加载 SubAgent 也受此匹配限制。
目录不可用时，`WithStaticFallback` 可以为原始用户任务选择已授权的静态
目标。每次根运行最多发送一次回退请求，计入一跳，并在 `fallback` 中返回目标
的执行结果。权限拒绝、目录响应异常、限流或调用方取消时直接结束搜索。

默认调用器使用 `PolarisRequestTimeout` 限制目录查询、静态回退、实例解析与
A2A 调用的耗时，并将单次 A2A 响应体限制为 4 MiB。适配器应用已校验的协议
绑定、租户和链路头，并拒绝 HTTP 重定向。

内置 polaris-go Agent 目录使用 SDKContext 的 `global.serverConnector.token`
鉴权（polarismesh/polaris-go#305）并使用 SDK 的本地目录缓存；需要调用方凭证时
请在创建 SDKContext 或设置 `config.PolarisToken` 时配置该 token。
`agent.WithCatalogToken(ctx, token)` 和 `WithCatalogContext` 用于自定义目录与
`naming.ContextInstanceLister`；传给内置目录的 catalog token 必须省略或与
SDKContext token 一致。该入口的 outgoing gRPC metadata 应省略
`x-polaris-token`。使用调用方凭证时，默认调用器要求提供
`naming.ContextInstanceLister`，由它调用 `agent.CatalogTokenFromContext(ctx)`
读取本次实例查询的有效凭证。

## 动态 SubAgent

需要 handoff 时，每次运行创建一个协调者。before-agent 回调在
`transfer_to_agent` 使用的真实调用中搜索并安装懒加载 SubAgent。

```go
agentRunner := runner.NewRunnerWithAgentFactory("example", "coordinator",
	func(_ context.Context, _ frameworkagent.RunOptions) (frameworkagent.Agent, error) {
		callbacks := frameworkagent.NewCallbacks().RegisterBeforeAgent(
			discovery.SubAgentCallback("refund", nil),
		)
		return llmagent.New("coordinator",
			llmagent.WithModel(modelInstance),
			llmagent.WithAgentCallbacks(callbacks),
		), nil
	},
)
```

使用两个固定工具时，为协调者注册 `discovery.BeforeAgent` 回调，使并行工具
批次共享本次运行的候选池。

## 调用链

能够继续委派的接收端应安装可信调用链中间件：

```go
server, err := polarisa2a.NewA2AServer(runtime, agentRunner,
	polarisa2a.WithChainContext(polarisa2a.ChainMiddlewareOptions{
		Require: true,
		Verify: verifyAuthenticatedUpstream,
	}),
)
```

校验器必须先认证上游，再信任其调用链头。下游 Agent 只能保持或收紧传入的
跳数上限。运行 Context 带有可信调用链时，通过 `Runtime.NewRemoteAgent`
发起的按名调用也消耗一跳并传递链路头。
