import { App, Button, Form, Input, InputNumber, Popconfirm, Radio, Select } from "antd";
import { Bot, Check, ChevronDown, Code2, Copy, Eye, EyeOff, KeyRound, Monitor, Plus, RefreshCw, Server, ShieldCheck, Sparkles, Terminal, Trash2 } from "lucide-react";
import { Fragment, useCallback, useEffect, useState } from "react";

import { AppModal } from "@/components/ui/product/app-modal";
import { formatDateTime } from "@/lib/format-usage";
import { approveAgentBudgetRequest, createMcpToken, getMcpStatus, listAgentBudgetRequests, listMcpTokens, revokeMcpToken, type AgentBudgetRequest, type CreateMcpTokenResult, type McpStatus, type McpToken } from "@/services/api/mcp-integration";
import { ApiError } from "@/services/api/request";
import { useUserStore } from "@/stores/use-user-store";

const expiryOptions = [
    { value: 7, label: "7 天" },
    { value: 30, label: "30 天" },
    { value: 90, label: "90 天" },
    { value: 365, label: "365 天" },
];

const permissionOptions = [
    {
        value: "auto",
        title: "自主执行",
        description: "在预算内连续创作，不为每一次生成打断你。",
    },
    {
        value: "request_approval",
        title: "生成前确认",
        description: "每次生成图片、视频或音频前，等待你确认。",
    },
    {
        value: "read_only",
        title: "只读",
        description: "只允许读取画布、任务和模型信息，不能执行创作。",
    },
] as const;

const agentClients = [
    {
        id: "codex",
        label: "Codex",
        description: "在 Codex 中直接调用 KinoTV 创作",
        Icon: Code2,
        recommended: true,
    },
    {
        id: "claude-code",
        label: "Claude Code",
        description: "通过命令行把创作能力交给 Claude",
        Icon: Terminal,
    },
    {
        id: "claude-desktop",
        label: "Claude Desktop",
        description: "在桌面客户端中常驻使用 KinoTV",
        Icon: Monitor,
    },
    {
        id: "other",
        label: "其他 MCP 客户端",
        description: "任何支持 stdio MCP 的兼容客户端",
        Icon: Sparkles,
    },
] as const;

type AgentClientID = (typeof agentClients)[number]["id"];
type AgentClient = (typeof agentClients)[number];

type CreateTokenForm = {
    name: string;
    expiresInDays: number;
    permissionMode: "read_only" | "request_approval" | "auto";
    maxCreditsPerRun: number;
    maxCreditsPerDay: number;
};

const flowSteps = ["选择客户端", "配置授权", "完成连接"];

const scopeLabels: Record<string, string> = {
    agent: "Agent 执行",
    canvas: "画布读写",
    tasks: "任务查询",
    models: "模型目录",
};

/**
 * 外部 Agent 接入中心。
 *
 * 用户面对的是“把工作空间授权给哪个 Agent”，而不是一组 MCP 令牌。
 * 后端仍然使用 MCPToken + AgentGrant，但页面把连接身份、权限、预算和凭证分层展示：
 * 主卡片只回答谁被授权、能做什么、什么时候到期，服务地址与协议收进高级设置。
 */
export function AgentConnectionCard() {
    const { message } = App.useApp();
    const byok = useUserStore((state) => state.features.customChannelsEnabled);
    const [status, setStatus] = useState<McpStatus | null>(null);
    const [tokens, setTokens] = useState<McpToken[]>([]);
    const [budgetRequests, setBudgetRequests] = useState<AgentBudgetRequest[]>([]);
    const [loading, setLoading] = useState(true);
    const [error, setError] = useState("");
    const [createOpen, setCreateOpen] = useState(false);
    const [createStep, setCreateStep] = useState(0);
    const [selectedClientId, setSelectedClientId] = useState<AgentClientID | null>(null);
    const [creating, setCreating] = useState(false);
    const [created, setCreated] = useState<CreateMcpTokenResult | null>(null);
    const [tokenVisible, setTokenVisible] = useState(false);
    const [busyId, setBusyId] = useState("");
    const [approvingId, setApprovingId] = useState("");
    const [copied, setCopied] = useState("");
    const [advancedOpen, setAdvancedOpen] = useState(false);
    const [showInactive, setShowInactive] = useState(false);
    const [form] = Form.useForm<CreateTokenForm>();
    const permissionMode = Form.useWatch("permissionMode", form);

    const load = useCallback(async () => {
        setLoading(true);
        try {
            const [nextStatus, nextTokens, nextRequests] = await Promise.all([getMcpStatus(), listMcpTokens(), listAgentBudgetRequests()]);
            setStatus(nextStatus);
            setTokens(nextTokens.tokens);
            setBudgetRequests(nextRequests.requests);
            setError("");
        } catch (loadError) {
            setError(loadError instanceof Error ? loadError.message : "读取连接状态失败");
        } finally {
            setLoading(false);
        }
    }, []);

    useEffect(() => {
        void load();
    }, [load]);

    const openCreate = () => {
        form.resetFields();
        form.setFieldsValue({
            name: "",
            expiresInDays: 30,
            permissionMode: "auto",
            maxCreditsPerRun: 1000,
            maxCreditsPerDay: 2000,
        });
        setSelectedClientId(null);
        setCreated(null);
        setTokenVisible(false);
        setCopied("");
        setCreateStep(0);
        setCreateOpen(true);
    };

    const closeCreate = () => {
        setCreateOpen(false);
        setCreateStep(0);
        setSelectedClientId(null);
        setCreated(null);
        setTokenVisible(false);
        setCopied("");
        form.resetFields();
    };

    const selectedClient = agentClients.find((client) => client.id === selectedClientId) ?? null;

    const nextFromClient = () => {
        if (!selectedClient) return;
        const currentName = String(form.getFieldValue("name") || "").trim();
        if (!currentName || currentName.startsWith("我的 ")) {
            form.setFieldValue("name", `我的 ${selectedClient.label}`);
        }
        setCreateStep(1);
    };

    const submitCreate = async () => {
        if (!selectedClient) {
            setCreateStep(0);
            return;
        }
        const values = await form.validateFields();
        setCreating(true);
        try {
            const result = await createMcpToken({
                // 后端只有一个 name 字段。把客户端身份写在连接名前缀，列表才能稳定地
                // 区分“Codex 连接”和“Claude 连接”，而不必改动现有令牌表结构。
                name: `${selectedClient.label} · ${values.name.trim()}`,
                expiresInDays: values.expiresInDays,
                permissionMode: values.permissionMode,
                maxCreditsPerRun: values.maxCreditsPerRun,
                maxCreditsPerDay: values.maxCreditsPerDay,
            });
            setCreated(result);
            setCreateStep(2);
            await load();
        } catch (createError) {
            message.error(createError instanceof ApiError ? createError.message : "创建连接失败，请稍后重试");
        } finally {
            setCreating(false);
        }
    };

    const revoke = async (token: McpToken) => {
        setBusyId(token.id);
        try {
            await revokeMcpToken(token.id);
            message.success("Agent 授权已撤销");
            await load();
        } catch (revokeError) {
            message.error(revokeError instanceof ApiError ? revokeError.message : "撤销失败，请稍后重试");
        } finally {
            setBusyId("");
        }
    };

    const approveBudget = async (request: AgentBudgetRequest) => {
        setApprovingId(request.id);
        try {
            await approveAgentBudgetRequest(request.id);
            message.success("已提高执行额度；Agent 需要开始新一轮才能继续");
            await load();
        } catch (approveError) {
            message.error(approveError instanceof ApiError ? approveError.message : "批准失败，请稍后重试");
        } finally {
            setApprovingId("");
        }
    };

    const copy = async (key: string, value: string) => {
        try {
            await navigator.clipboard.writeText(value);
            setCopied(key);
            window.setTimeout(() => setCopied(""), 1600);
        } catch {
            message.error("复制失败，请手动选择文本");
        }
    };

    const baseUrl = status?.baseUrl || window.location.origin;
    const activeTokens = tokens.filter(isTokenActive);
    const inactiveTokens = tokens.filter((token) => !isTokenActive(token));
    const pendingRequests = budgetRequests.filter((request) => request.status === "pending");
    const createdClient = created ? detectClient(created.tokenView.name) : null;

    return (
        <section className="agent-access" aria-labelledby="agent-access-title">
            <header className="agent-access-head">
                <div className="agent-access-heading">
                    <span className="agent-access-mark" aria-hidden>
                        <Bot />
                    </span>
                    <div className="agent-access-copy">
                        <h2 id="agent-access-title">外部 Agent 接入</h2>
                        <p>让外部 AI Agent 安全访问你的 KinoTV 工作空间，读取画布、执行创作并生成素材。</p>
                    </div>
                </div>
                <div className="agent-access-actions">
                    <Button icon={<RefreshCw className="size-4" />} loading={loading} onClick={() => void load()}>
                        刷新
                    </Button>
                    <Button type="primary" icon={<Plus className="size-4" />} disabled={status ? !status.enabled : false} onClick={openCreate}>
                        添加 Agent
                    </Button>
                </div>
            </header>

            <div className="agent-access-overview">
                <span className="agent-access-count">
                    <i aria-hidden />
                    {activeTokens.length > 0 ? `${activeTokens.length} 个 Agent 已连接` : "尚未连接外部 Agent"}
                </span>
                <span>授权、预算与操作范围由 KinoTV 服务端统一校验</span>
            </div>

            {error ? <p className="account-error agent-access-error">{error}</p> : null}

            {pendingRequests.length > 0 ? (
                <section className="agent-budget-request" aria-labelledby="agent-budget-request-title">
                    <div className="agent-budget-request-head">
                        <span className="agent-budget-request-icon" aria-hidden>
                            <ShieldCheck />
                        </span>
                        <div>
                            <h3 id="agent-budget-request-title">需要你确认的执行额度</h3>
                            <p>Agent 只能提交申请，不能自行提高额度。批准后，它需要开始新一轮才能继续。</p>
                        </div>
                    </div>
                    {pendingRequests.map((request) => (
                        <div key={request.id} className="agent-budget-request-row">
                            <div className="agent-budget-request-copy">
                                <span>
                                    申请把单轮上限提高到 <b>{formatCredits(request.requestedCredits)}</b>
                                </span>
                                {request.reason ? <span>{request.reason}</span> : null}
                                <small>
                                    运行 {shortID(request.runId)} · {formatDateTime(request.createdAt)}
                                </small>
                            </div>
                            <Button type="primary" size="small" loading={approvingId === request.id} onClick={() => void approveBudget(request)}>
                                批准额度
                            </Button>
                        </div>
                    ))}
                </section>
            ) : null}

            <section className="agent-connections" aria-labelledby="agent-connections-title">
                <div className="agent-section-head">
                    <div>
                        <h3 id="agent-connections-title">已连接的 Agent</h3>
                        <p>每个连接都可以单独授权、设置预算和撤销。</p>
                    </div>
                    <span>{activeTokens.length}</span>
                </div>

                {activeTokens.length > 0 ? (
                    <div className="agent-connection-list">
                        {activeTokens.map((token) => (
                            <AgentConnectionItem key={token.id} token={token} busy={busyId === token.id} byok={byok} onRevoke={revoke} />
                        ))}
                    </div>
                ) : (
                    <div className="agent-empty">
                        <span className="agent-empty-mark" aria-hidden>
                            <Bot />
                        </span>
                        <strong>{loading ? "正在读取连接…" : "还没有连接 Agent"}</strong>
                        <p>{loading ? "连接信息马上就好。" : "添加 Codex、Claude Code 或其他 MCP 客户端，让它们在你的授权范围内直接创作。"}</p>
                    </div>
                )}

                {inactiveTokens.length > 0 ? (
                    <div className="agent-inactive">
                        <button type="button" className="agent-inactive-toggle" aria-expanded={showInactive} onClick={() => setShowInactive((value) => !value)}>
                            <span>已失效的连接</span>
                            <span>
                                {inactiveTokens.length}
                                <ChevronDown className={showInactive ? "is-open" : ""} aria-hidden />
                            </span>
                        </button>
                        {showInactive ? (
                            <div className="agent-connection-list agent-connection-list-inactive">
                                {inactiveTokens.map((token) => (
                                    <AgentConnectionItem key={token.id} token={token} busy={busyId === token.id} byok={byok} onRevoke={revoke} />
                                ))}
                            </div>
                        ) : null}
                    </div>
                ) : null}
            </section>

            <section className="agent-service-info">
                <button type="button" className="agent-service-toggle" aria-expanded={advancedOpen} onClick={() => setAdvancedOpen((value) => !value)}>
                    <span className="agent-service-toggle-icon" aria-hidden>
                        <Server />
                    </span>
                    <span className="agent-service-toggle-copy">
                        <b>连接服务信息</b>
                        <small>MCP 服务地址、运行方式与鉴权信息</small>
                    </span>
                    <ChevronDown className={advancedOpen ? "is-open" : ""} aria-hidden />
                </button>
                {advancedOpen ? (
                    <div className="agent-service-body">
                        <div className="agent-service-row">
                            <span>API 服务地址</span>
                            <div>
                                <code>{baseUrl}</code>
                                <Button size="small" type="text" icon={copied === "base-url" ? <Check className="size-3.5" /> : <Copy className="size-3.5" />} onClick={() => void copy("base-url", baseUrl)}>
                                    {copied === "base-url" ? "已复制" : "复制"}
                                </Button>
                            </div>
                        </div>
                        <div className="agent-service-facts">
                            <div>
                                <span>连接方式</span>
                                <b>stdio · kinotv-mcp</b>
                            </div>
                            <div>
                                <span>鉴权方式</span>
                                <b>Bearer 访问凭证</b>
                            </div>
                            <div>
                                <span>服务状态</span>
                                <b>{status?.enabled ? "已启用" : "未启用"}</b>
                            </div>
                        </div>
                        <p>添加 Agent 时会自动生成对应客户端配置，通常不需要手动修改这些信息。</p>
                    </div>
                ) : null}
            </section>

            <AppModal open={createOpen} width={760} title={null} footer={null} className="agent-create-modal" styles={{ body: { padding: 0 } }} onCancel={closeCreate}>
                <div className="agent-create-shell">
                    <header className="agent-create-head">
                        <span className="agent-create-kicker">授权新的 Agent</span>
                        <h2>{createStep === 0 ? "选择你的 AI 客户端" : createStep === 1 ? "配置授权范围" : "连接已经就绪"}</h2>
                        <p>
                            {createStep === 0
                                ? "选择要访问 KinoTV 工作空间的客户端，我们会为它生成合适的连接配置。"
                                : createStep === 1
                                  ? "决定这个 Agent 能做什么、可以连续工作多久，以及授权何时结束。"
                                  : "把下面的配置交给客户端。首次调用成功后，连接状态和最近使用时间会在这里更新。"}
                        </p>
                    </header>

                    <div className="agent-flow-progress" aria-label={`步骤 ${createStep + 1} / 3`}>
                        {flowSteps.map((label, index) => (
                            <Fragment key={label}>
                                <div className={`agent-flow-step ${index === createStep ? "is-current" : ""} ${index < createStep ? "is-done" : ""}`}>
                                    <span>{index < createStep ? <Check /> : index + 1}</span>
                                    <b>{label}</b>
                                </div>
                                {index < flowSteps.length - 1 ? <i className={index < createStep ? "is-done" : ""} aria-hidden /> : null}
                            </Fragment>
                        ))}
                    </div>

                    <div className="agent-create-body">
                        {createStep === 0 ? (
                            <div className="agent-client-grid" role="group" aria-label="AI 客户端">
                                {agentClients.map((client) => {
                                    const Icon = client.Icon;
                                    const selected = selectedClientId === client.id;
                                    return (
                                        <button key={client.id} type="button" className={`agent-client-option ${selected ? "is-selected" : ""}`} aria-pressed={selected} onClick={() => setSelectedClientId(client.id)}>
                                            <span className={`agent-client-mark is-${client.id}`} aria-hidden>
                                                <Icon />
                                            </span>
                                            <span className="agent-client-copy">
                                                <span>
                                                    <b>{client.label}</b>
                                                    {"recommended" in client && client.recommended ? <em>推荐</em> : null}
                                                </span>
                                                <small>{client.description}</small>
                                            </span>
                                            <span className="agent-client-check" aria-hidden>
                                                {selected ? <Check /> : null}
                                            </span>
                                        </button>
                                    );
                                })}
                            </div>
                        ) : null}

                        {createStep === 1 ? (
                            <Form form={form} layout="vertical" requiredMark={false} className="agent-auth-form">
                                <div className="agent-auth-client">
                                    {selectedClient ? (
                                        <>
                                            <span className={`agent-client-mark is-${selectedClient.id}`} aria-hidden>
                                                <selectedClient.Icon />
                                            </span>
                                            <div>
                                                <b>{selectedClient.label}</b>
                                                <span>将获得访问此工作空间的授权</span>
                                            </div>
                                            <Button size="small" type="text" onClick={() => setCreateStep(0)}>
                                                更换
                                            </Button>
                                        </>
                                    ) : null}
                                </div>

                                <Form.Item
                                    name="name"
                                    label="连接名称"
                                    rules={[
                                        { required: true, whitespace: true, message: "请填写连接名称" },
                                        { max: 60, message: "连接名称不能超过 60 个字符" },
                                    ]}
                                >
                                    <Input maxLength={60} placeholder={selectedClient ? `例如：${selectedClient.label} on Mac` : "例如：我的创作助手"} />
                                </Form.Item>

                                <div className="agent-scope-box">
                                    <div className="agent-scope-box-head">
                                        <span>授权范围</span>
                                        <small>默认开放创作所需的最小能力</small>
                                    </div>
                                    <div className="agent-scope-chips">
                                        <span>画布读写</span>
                                        <span>Agent 执行</span>
                                        <span>素材生成</span>
                                        <span>任务与模型查询</span>
                                    </div>
                                </div>

                                <Form.Item name="permissionMode" label="执行方式" rules={[{ required: true, message: "请选择执行方式" }]}>
                                    <Radio.Group className="agent-permission-list">
                                        {permissionOptions.map((option) => (
                                            <Radio key={option.value} value={option.value} className="agent-permission-option">
                                                <span className="agent-permission-copy">
                                                    <b>{option.title}</b>
                                                    <small>{option.description}</small>
                                                </span>
                                            </Radio>
                                        ))}
                                    </Radio.Group>
                                </Form.Item>

                                {permissionMode !== "read_only" ? (
                                    <div className="agent-budget-grid">
                                        <Form.Item
                                            name="maxCreditsPerRun"
                                            label="单轮执行上限"
                                            dependencies={["permissionMode"]}
                                            rules={[
                                                { required: true, message: "请填写单轮上限" },
                                                ({ getFieldValue }) => ({
                                                    validator(_, value: number) {
                                                        if (getFieldValue("permissionMode") !== "auto" || value > 0) return Promise.resolve();
                                                        return Promise.reject(new Error("自主执行必须设置单轮上限"));
                                                    },
                                                }),
                                            ]}
                                        >
                                            <InputNumber className="w-full" min={1} max={10_000_000} precision={0} suffix="积分" />
                                        </Form.Item>
                                        <Form.Item
                                            name="maxCreditsPerDay"
                                            label="每日执行上限"
                                            dependencies={["permissionMode", "maxCreditsPerRun"]}
                                            rules={[
                                                { required: true, message: "请填写每日上限" },
                                                ({ getFieldValue }) => ({
                                                    validator(_, value: number) {
                                                        if (getFieldValue("permissionMode") !== "auto" || value > 0) {
                                                            const perRun = Number(getFieldValue("maxCreditsPerRun") || 0);
                                                            if (value >= perRun) return Promise.resolve();
                                                            return Promise.reject(new Error("每日上限不能低于单轮上限"));
                                                        }
                                                        return Promise.reject(new Error("自主执行必须设置每日上限"));
                                                    },
                                                }),
                                            ]}
                                        >
                                            <InputNumber className="w-full" min={1} max={10_000_000} precision={0} suffix="积分" />
                                        </Form.Item>
                                    </div>
                                ) : null}

                                <div className="agent-auth-grid">
                                    <Form.Item name="expiresInDays" label="授权有效期" rules={[{ required: true, message: "请选择有效期" }]}>
                                        <Select options={expiryOptions} />
                                    </Form.Item>
                                    <div className="agent-auth-note">
                                        <ShieldCheck aria-hidden />
                                        <span>{byok ? "BYOK 模式只把额度当作防失控上限，不会扣除平台积分；实际调用费用由你配置的模型渠道结算。" : "每日额度会在所有 Agent 和运行之间共享；达到上限后需要你确认才能继续。"}</span>
                                    </div>
                                </div>
                            </Form>
                        ) : null}

                        {createStep === 2 && created && createdClient ? (
                            <div className="agent-create-success">
                                <div className="agent-success-title">
                                    <span aria-hidden>
                                        <Check />
                                    </span>
                                    <div>
                                        <h3>{createdClient.label} 已连接到 KinoTV</h3>
                                        <p>
                                            {connectionName(created.tokenView.name)} · {created.tokenView.expiresAt ? `${formatDate(created.tokenView.expiresAt)} 到期` : "长期有效"}
                                        </p>
                                    </div>
                                    <em>
                                        <i aria-hidden />
                                        等待首次调用
                                    </em>
                                </div>

                                <div className="agent-secret-panel">
                                    <div className="agent-secret-head">
                                        <span>
                                            <KeyRound aria-hidden />
                                            访问凭证
                                        </span>
                                        <small>只显示这一次</small>
                                    </div>
                                    <div className="agent-secret-row">
                                        <code>{tokenVisible ? created.token : maskToken(created.token)}</code>
                                        <Button
                                            size="small"
                                            type="text"
                                            aria-label={tokenVisible ? "隐藏凭证" : "显示凭证"}
                                            icon={tokenVisible ? <EyeOff className="size-3.5" /> : <Eye className="size-3.5" />}
                                            onClick={() => setTokenVisible((value) => !value)}
                                        />
                                        <Button size="small" type="text" icon={copied === "new-token" ? <Check className="size-3.5" /> : <Copy className="size-3.5" />} onClick={() => void copy("new-token", created.token)}>
                                            {copied === "new-token" ? "已复制" : "复制"}
                                        </Button>
                                    </div>
                                </div>

                                <div className="agent-config-panel">
                                    <div className="agent-config-head">
                                        <span>{clientConfigTitle(createdClient.id)}</span>
                                        <Button
                                            size="small"
                                            type="text"
                                            icon={copied === "config" ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}
                                            onClick={() => void copy("config", clientConfigSnippet(createdClient.id, baseUrl, created.token))}
                                        >
                                            {copied === "config" ? "已复制" : "复制配置"}
                                        </Button>
                                    </div>
                                    <pre className="mcp-token-code">{clientConfigSnippet(createdClient.id, baseUrl, created.token)}</pre>
                                </div>

                                <p className="agent-success-note">
                                    配置里的 <code className="account-code">/absolute/path/to/kinotv-mcp</code> 需替换为本机 MCP 程序路径。关闭窗口后凭证无法再次查看；如果遗失，请撤销连接并重新添加。
                                </p>
                            </div>
                        ) : null}
                    </div>

                    <footer className="agent-create-footer">
                        <span>{createStep < 2 ? "凭证只在创建成功时显示一次" : "可以随时在 Agent 接入中心撤销这条授权"}</span>
                        <div>
                            {createStep > 0 && createStep < 2 ? (
                                <Button disabled={creating} onClick={() => setCreateStep((step) => Math.max(0, step - 1))}>
                                    上一步
                                </Button>
                            ) : null}
                            {createStep === 0 ? (
                                <Button type="primary" disabled={!selectedClient} onClick={nextFromClient}>
                                    下一步
                                </Button>
                            ) : null}
                            {createStep === 1 ? (
                                <Button type="primary" loading={creating} onClick={() => void submitCreate()}>
                                    授权并生成凭证
                                </Button>
                            ) : null}
                            {createStep === 2 ? (
                                <Button type="primary" onClick={closeCreate}>
                                    完成
                                </Button>
                            ) : null}
                        </div>
                    </footer>
                </div>
            </AppModal>
        </section>
    );
}

function AgentConnectionItem({ token, busy, byok, onRevoke }: { token: McpToken; busy: boolean; byok: boolean; onRevoke: (token: McpToken) => Promise<void> }) {
    const client = detectClient(token.name);
    const ClientIcon = client.Icon;
    const state = tokenState(token);
    const scopes = token.scopes.length ? token.scopes : ["agent", "canvas", "tasks", "models"];

    return (
        <article className={`agent-connection-item ${state.tone === "active" ? "" : "is-inactive"}`}>
            <div className="agent-connection-top">
                <div className="agent-connection-identity">
                    <span className={`agent-client-mark is-${client.id}`} aria-hidden>
                        <ClientIcon />
                    </span>
                    <div>
                        <div className="agent-connection-title">
                            <h4>{connectionName(token.name)}</h4>
                            <span className={`agent-status is-${state.tone}`}>
                                <i aria-hidden />
                                {state.label}
                            </span>
                        </div>
                        <p>
                            {client.label} · 最近使用 {token.lastUsedAt ? relativeTime(token.lastUsedAt) : "从未使用"}
                        </p>
                    </div>
                </div>
            </div>

            <dl className="agent-connection-facts">
                <div className="agent-fact-wide">
                    <dt>授权范围</dt>
                    <dd className="agent-scope-list">
                        {scopes.map((scope) => (
                            <span key={scope}>{scopeLabels[scope] ?? scope}</span>
                        ))}
                    </dd>
                </div>
                <div>
                    <dt>执行额度</dt>
                    <dd>{byok ? "防失控上限 · 不扣平台积分" : "单轮 / 每日"}</dd>
                    <small>
                        单轮 {formatCompactCredits(token.maxCreditsPerRun)} · 每日 {formatCompactCredits(token.maxCreditsPerDay)}
                    </small>
                </div>
                <div>
                    <dt>有效期</dt>
                    <dd>{token.expiresAt ? `${formatDate(token.expiresAt)} 到期` : "长期有效"}</dd>
                </div>
            </dl>

            <div className="agent-connection-foot">
                <span className="agent-credential">
                    <KeyRound aria-hidden />
                    凭证 {maskPrefix(token.prefix)}
                </span>
                {!token.revokedAt ? (
                    <Popconfirm title="撤销这个 Agent 的授权？" description="对方会立即失去访问权限；正在运行的 Agent 会在下一次调用时停止。" okText="撤销授权" cancelText="取消" onConfirm={() => void onRevoke(token)}>
                        <Button size="small" type="text" danger loading={busy} icon={<Trash2 className="size-3.5" />}>
                            撤销授权
                        </Button>
                    </Popconfirm>
                ) : null}
            </div>
        </article>
    );
}

function isExpired(token: McpToken) {
    return Boolean(token.expiresAt && new Date(token.expiresAt).getTime() <= Date.now());
}

function isTokenActive(token: McpToken) {
    return !token.revokedAt && !isExpired(token);
}

function tokenState(token: McpToken) {
    if (token.revokedAt) return { label: "已撤销", tone: "revoked" as const };
    if (isExpired(token)) return { label: "已过期", tone: "expired" as const };
    return { label: "有效", tone: "active" as const };
}

function detectClient(name: string): AgentClient {
    const normalized = name.trim().toLowerCase();
    if (normalized.includes("claude desktop")) return agentClients[2];
    if (normalized.includes("claude code") || normalized.startsWith("claude")) return agentClients[1];
    if (normalized.includes("codex")) return agentClients[0];
    return agentClients[3];
}

function connectionName(value: string) {
    const client = detectClient(value);
    const prefix = `${client.label} · `;
    if (!value.startsWith(prefix)) return value;
    return value.slice(prefix.length).trim() || "默认连接";
}

function shortID(value: string) {
    return value.length > 12 ? `${value.slice(0, 12)}…` : value;
}

function formatCredits(value?: number) {
    return Number.isFinite(value) && value ? `${Number(value).toLocaleString("zh-CN")} 积分` : "未设置";
}

function formatCompactCredits(value?: number) {
    if (!Number.isFinite(value) || !value) return "未设置";
    if (value >= 10_000 && value % 10_000 === 0) return `${value / 10_000} 万`;
    return Number(value).toLocaleString("zh-CN");
}

function formatDate(value: string) {
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return "—";
    return date.toLocaleDateString("zh-CN", { year: "numeric", month: "2-digit", day: "2-digit" }).replaceAll("/", ".");
}

function relativeTime(value: string) {
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return "—";
    const seconds = Math.max(0, Math.round((Date.now() - date.getTime()) / 1000));
    if (seconds < 60) return "刚刚";
    if (seconds < 3600) return `${Math.floor(seconds / 60)} 分钟前`;
    if (seconds < 86_400) return `${Math.floor(seconds / 3600)} 小时前`;
    return formatDate(value);
}

function maskToken(value: string) {
    return `••••••••••••${value.slice(-4)}`;
}

function maskPrefix(value: string) {
    return `••••••••${value.slice(-4)}`;
}

function clientConfigTitle(clientId: AgentClientID) {
    switch (clientId) {
        case "codex":
            return "Codex · 终端配置";
        case "claude-code":
            return "Claude Code · 终端配置";
        case "claude-desktop":
            return "Claude Desktop · JSON 配置";
        default:
            return "通用 MCP · JSON 配置";
    }
}

function clientConfigSnippet(clientId: AgentClientID, baseUrl: string, token: string) {
    switch (clientId) {
        case "codex":
            return `codex mcp add kinotv \\
  --env KINOTV_MCP_BASE_URL=${baseUrl} \\
  --env KINOTV_MCP_ACCESS_TOKEN=${token} \\
  -- /absolute/path/to/kinotv-mcp`;
        case "claude-code":
            return `claude mcp add kinotv \\
  -e KINOTV_MCP_BASE_URL=${baseUrl} \\
  -e KINOTV_MCP_ACCESS_TOKEN=${token} \\
  -- /absolute/path/to/kinotv-mcp`;
        default:
            return genericMcpJSON(baseUrl, token);
    }
}

function genericMcpJSON(baseUrl: string, token: string) {
    return JSON.stringify(
        {
            mcpServers: {
                kinotv: {
                    command: "/absolute/path/to/kinotv-mcp",
                    env: {
                        KINOTV_MCP_BASE_URL: baseUrl,
                        KINOTV_MCP_ACCESS_TOKEN: token,
                    },
                },
            },
        },
        null,
        2,
    );
}
