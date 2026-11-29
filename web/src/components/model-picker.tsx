import { useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type CSSProperties, type KeyboardEvent } from "react";
import { Check, ChevronDown, ChevronLeft, Plus } from "lucide-react";
import { Popover } from "antd";

import { canvasThemes, type CanvasTheme } from "@/lib/canvas-theme";
import { compatibleModelInGroup, configuredModelDisplayName, flattenModelGroupsByDisplayName, groupModelsByDisplayName, isPlatformOnlyCatalog, modelCompatibilityError, resolveCompatibleModel, type DisplayModelGroup, type ModelRequirements } from "@/lib/model-selection";
import { cn } from "@/lib/utils";
import { modelDisplayName, modelIcon, modelOptionName, PUBLIC_MODEL_CATALOG_ID, resolveModelChannel, selectableModelsByCapability, type AiConfig, type ModelCapability } from "@/stores/use-config-store";
import { useActiveTheme } from "@/stores/canvas/use-canvas-theme-store";
import { ModelLogo } from "@/components/model-logo";
import { modelBrandIconId } from "@/lib/model-brand-icon";

type ModelPickerProps = {
    config: AiConfig;
    value?: string;
    onChange: (model: string) => void;
    capability?: ModelCapability;
    className?: string;
    popoverClassName?: string;
    fullWidth?: boolean;
    placeholder?: string;
    onMissingConfig?: () => void;
    variant?: "default" | "creation";
    requirements?: ModelRequirements;
    showConfiguredModelName?: boolean;
};

export function ModelPicker({
    config,
    value,
    onChange,
    capability,
    className,
    popoverClassName,
    fullWidth = false,
    placeholder = "选择模型",
    onMissingConfig,
    variant = "creation",
    requirements,
    showConfiguredModelName = false,
}: ModelPickerProps) {
    const pickerId = useId();
    // 双保险：即使 store merge 写出非法 theme，这里也兜底到 dark，避免 "reading 'node'" 崩溃
    const rawTheme = useActiveTheme();
    const theme = (canvasThemes[rawTheme as keyof typeof canvasThemes] ?? canvasThemes.dark) as CanvasTheme;
    const [open, setOpen] = useState(false);
    const [activeGroupKey, setActiveGroupKey] = useState<string | null>(null);
    const [previewedModel, setPreviewedModel] = useState("");
    const [triggerWidth, setTriggerWidth] = useState<number | null>(null);
    const menuRef = useRef<HTMLDivElement>(null);
    const triggerRef = useRef<HTMLButtonElement>(null);
    const options = useMemo(() => Array.from(new Set(selectableModelsByCapability(config, capability).filter(Boolean))), [capability, config]);
    const optionGroups = useMemo(() => {
        const channelGroups = config.channels
            .map((channel) => ({
                key: channel.id,
                label: channel.name || "未命名渠道",
                scope: channel.id === PUBLIC_MODEL_CATALOG_ID ? "" : channel.scope === "system" ? "平台服务" : "我的模型",
                models: groupModelsByDisplayName(
                    config,
                    options.filter((model) => resolveModelChannel(config, model).id === channel.id),
                ),
            }))
            .filter((group) => group.models.length);
        // options 已由当前有效渠道重建；任何无法解析渠道的旧值都直接丢弃，
        // 不再显示“其他模型 / 未指定渠道”这种不可用入口。
        return channelGroups;
    }, [config, options]);
    // 平台目录下渠道只是"从哪个上游账号出账"，对用户没有区分意义：直接平铺型号，
    // 不把渠道名（Replicate · 主账号 这类）带到创作端。判定与合并逻辑在 lib 里，
    // 便于单独测试。
    const platformOnlyCatalog = useMemo(() => isPlatformOnlyCatalog(config, options), [config, options]);
    const flatModelGroups = useMemo(() => (platformOnlyCatalog ? flattenModelGroupsByDisplayName(config, options) : []), [config, options, platformOnlyCatalog]);
    const storedCurrent = value?.trim() || "";
    // 参数档位会在选中模型后由调用方归一到其能力配置，不能因为旧模型留下的参数而禁止切换。
    const selectionRequirements = requirements ? { ...requirements, videoSeconds: undefined, imageSize: undefined, options: undefined } : undefined;
    const resolvedCurrent = resolveCompatibleModel(config, storedCurrent, selectionRequirements) || storedCurrent;
    // 旧画布可能保存过已下架或前端历史内置模型；它们不能重新进入当前可选目录。
    const current = options.includes(resolvedCurrent) ? resolvedCurrent : "";
    const creationVariant = variant === "creation";
    // 没有可选模型时直接说明原因：上游那套"占位模型名"（2.0 / Lib Image 2.5 Pro）
    // 会让人以为平台已经提供该能力，点下去才发现没有。
    const triggerLabel = current
        ? (creationVariant ? pickerModelDisplayName(config, current, showConfiguredModelName) : pickerModelOptionLabel(config, current, showConfiguredModelName))
        : options.length
          ? placeholder
          : onMissingConfig
            ? "连接模型"
            : emptyModelLabel(config, capability);
    // 触发器与选项行都显示真实品牌图标：后台配置的 icon 优先，没配就按厂商兜底。
    const triggerLogo = pickerLogoIcon(config, current);

    useLayoutEffect(() => {
        const trigger = triggerRef.current;
        if (!trigger) return;
        const updateTriggerWidth = () => setTriggerWidth(Math.ceil(trigger.getBoundingClientRect().width));
        updateTriggerWidth();
        const observer = new ResizeObserver(updateTriggerWidth);
        observer.observe(trigger);
        return () => observer.disconnect();
    }, [className, fullWidth, variant, value]);

    useEffect(() => {
        const closeOtherPicker = (event: Event) => {
            if ((event as CustomEvent<string>).detail !== pickerId) setOpen(false);
        };
        window.addEventListener("model-picker-open", closeOtherPicker);
        return () => window.removeEventListener("model-picker-open", closeOtherPicker);
    }, [pickerId]);

    useEffect(() => {
        if (!open) return;
        // 画布拖拽从 pointerdown 开始，须在捕获阶段关闭 Portal 菜单，避免菜单与触发器分离。
        const closeOnOutsidePointer = (event: PointerEvent) => {
            const target = event.target;
            if (!(target instanceof Node)) return;
            if (triggerRef.current?.contains(target) || menuRef.current?.contains(target)) return;
            setOpen(false);
        };
        window.addEventListener("pointerdown", closeOnOutsidePointer, true);
        return () => window.removeEventListener("pointerdown", closeOnOutsidePointer, true);
    }, [open]);

    const setPickerOpen = (nextOpen: boolean) => {
        // 没有可用模型时，触发器就是"去配置"的入口：不再打开空菜单，也不让它
        // 变成一个看起来能点、点了没反应的禁用按钮。
        if (nextOpen && !options.length) {
            onMissingConfig?.();
            return;
        }
        if (nextOpen) window.dispatchEvent(new CustomEvent("model-picker-open", { detail: pickerId }));
        if (nextOpen) {
            setPreviewedModel(current || options[0] || "");
            setActiveGroupKey(null);
        }
        setOpen(nextOpen);
    };
    const focusMenuOption = (last = false) => {
        window.requestAnimationFrame(() => {
            const buttons = menuRef.current?.querySelectorAll<HTMLButtonElement>('[role="option"]');
            const target = last ? buttons?.item((buttons?.length || 1) - 1) : buttons?.item(0);
            target?.focus();
        });
    };
    const handleTriggerKeyDown = (event: KeyboardEvent<HTMLButtonElement>) => {
        if (event.key !== "ArrowDown" && event.key !== "ArrowUp") return;
        event.preventDefault();
        setPickerOpen(true);
        focusMenuOption(event.key === "ArrowUp");
    };
    const handleMenuKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
        if (event.key === "Escape") {
            event.preventDefault();
            setOpen(false);
            triggerRef.current?.focus();
            return;
        }
        if (!["ArrowDown", "ArrowUp", "Home", "End"].includes(event.key)) return;
        const buttons = Array.from(event.currentTarget.querySelectorAll<HTMLButtonElement>('[role="option"]'));
        if (!buttons.length) return;
        event.preventDefault();
        const activeIndex = buttons.indexOf(document.activeElement as HTMLButtonElement);
        const nextIndex = event.key === "Home" ? 0 : event.key === "End" ? buttons.length - 1 : event.key === "ArrowUp" ? Math.max(0, activeIndex - 1) : Math.min(buttons.length - 1, activeIndex + 1);
        buttons[nextIndex]?.focus();
    };
    // 模型行渲染：两级菜单的模型页和平台目录的扁平列表共用同一份，
    // 避免两处各写一遍选中态、禁用原因和图标逻辑后慢慢跑偏。
    const renderModelOptions = (modelGroups: DisplayModelGroup[]) => (
        <div className="canvas-model-picker-options grid min-w-0 gap-1">
            {modelGroups.map((modelGroup) => {
                const selected = modelGroup.models.includes(current);
                const model = compatibleModelInGroup(config, modelGroup.models, selectionRequirements, selected ? current : undefined);
                const displayModel = model || (selected ? current : modelGroup.models[0]);
                const disabledReason = model ? "" : modelCompatibilityError(config, modelGroup.models[0], selectionRequirements) || "当前输入不符合该模型能力";
                return (
                    <button
                        key={modelGroup.key}
                        type="button"
                        role="option"
                        aria-selected={selected}
                        aria-disabled={Boolean(disabledReason)}
                        disabled={Boolean(disabledReason)}
                        title={disabledReason || pickerModelOptionLabel(config, displayModel, showConfiguredModelName)}
                        className={cn("canvas-model-picker-option disabled:cursor-not-allowed disabled:opacity-45", previewedModel === displayModel && "is-previewed")}
                        style={{ background: selected ? theme.toolbar.activeBg : "transparent", color: theme.node.text }}
                        onMouseEnter={() => setPreviewedModel(displayModel)}
                        onFocus={() => setPreviewedModel(displayModel)}
                        onClick={() => {
                            if (!model) return;
                            onChange(model);
                            setOpen(false);
                            window.requestAnimationFrame(() => triggerRef.current?.focus());
                        }}
                    >
                        <ModelLabel
                            config={config}
                            model={displayModel}
                            showConfiguredModelName={showConfiguredModelName}
                            showIcon={creationVariant}
                        />
                        {selected ? <Check className="canvas-model-picker-option-check ml-1 shrink-0" style={{ color: theme.node.activeStroke }} /> : null}
                    </button>
                );
            })}
        </div>
    );

    const content = (
        <div
            ref={menuRef}
            data-canvas-no-zoom
            className={cn(
                "canvas-model-picker-menu creation-model-picker-menu max-w-[calc(100vw-24px)]",
                platformOnlyCatalog ? "is-flat-list" : activeGroupKey === null ? "is-brand-list" : "is-model-list",
            )}
            style={
                {
                    background: theme.node.panel,
                    color: theme.node.text,
                    "--canvas-model-picker-trigger-width": triggerWidth ? String(triggerWidth) + "px" : undefined,
                } as CSSProperties
            }
            role="listbox"
            aria-label={placeholder}
            onKeyDown={handleMenuKeyDown}
            onMouseDown={(event) => event.stopPropagation()}
            onPointerDown={(event) => event.stopPropagation()}
        >
            {optionGroups.length ? (
                platformOnlyCatalog ? (
                    renderModelOptions(flatModelGroups)
                ) : activeGroupKey === null ? (
                    <div className="canvas-model-picker-brands" aria-label="选择模型品牌">
                        {optionGroups.map((group) => {
                            const groupCurrent = group.models.find((item) => item.models.includes(current));
                            const firstModel = groupCurrent?.models[0] || group.models[0]?.models[0] || "";
                            // 渠道名里带厂商时给出行标，认不出来的渠道保持纯文字行。
                            const brandLogo = modelBrandIconId(group.label);
                            return <button key={group.key} type="button" className="canvas-model-picker-brand" onClick={() => { setActiveGroupKey(group.key); setPreviewedModel(firstModel); }}>
                                {brandLogo ? <span className="canvas-model-picker-brand-icon"><ModelLogo icon={brandLogo} size={18} /></span> : null}
                                <span className="canvas-model-picker-brand-copy"><strong>{group.label}</strong><small>{group.models.length} 个模型{group.scope ? ` · ${group.scope}` : ""}</small></span>
                                <ChevronDown className="canvas-model-picker-brand-arrow" aria-hidden="true" />
                            </button>;
                        })}
                    </div>
                ) : <div className="canvas-model-picker-two-pane">
                    <div className="canvas-model-picker-brand-rail" aria-label="模型品牌">
                        {optionGroups.map((group) => {
                            const groupCurrent = group.models.find((item) => item.models.includes(current));
                            const firstModel = groupCurrent?.models[0] || group.models[0]?.models[0] || "";
                            // 渠道名里带厂商时给出行标，认不出来的渠道保持纯文字行。
                            const brandLogo = modelBrandIconId(group.label);
                            return <button key={group.key} type="button" className={cn("canvas-model-picker-brand", activeGroupKey === group.key && "is-active")} aria-pressed={activeGroupKey === group.key} onClick={() => { setActiveGroupKey(group.key); setPreviewedModel(firstModel); }}>
                                {brandLogo ? <span className="canvas-model-picker-brand-icon"><ModelLogo icon={brandLogo} size={18} /></span> : null}
                                <span className="canvas-model-picker-brand-copy"><strong>{group.label}</strong><small>{group.models.length} 个模型{group.scope ? ` · ${group.scope}` : ""}</small></span>
                                <ChevronDown className="canvas-model-picker-brand-arrow" aria-hidden="true" />
                            </button>;
                        })}
                    </div>
                    {optionGroups.filter((group) => group.key === activeGroupKey).map((group) => <section key={group.key} className="canvas-model-picker-group canvas-model-picker-model-pane min-w-0 overflow-hidden">
                        <div className="canvas-model-picker-secondary-head">
                            <button type="button" className="canvas-model-picker-back" onClick={() => setActiveGroupKey(null)} aria-label="返回品牌列表"><ChevronLeft /></button>
                            <span><strong>{group.label}</strong>{group.scope ? <small>{group.scope}</small> : null}</span>
                        </div>
                        {renderModelOptions(group.models)}
                    </section>)}
                </div>
            ) : (
                <div className="canvas-model-picker-empty" style={{ color: theme.node.muted }}>
                    {emptyModelLabel(config, capability)}
                </div>
            )}
        </div>
    );

    return (
        <div className={cn(fullWidth ? "w-full min-w-0" : "w-fit max-w-full")} onMouseDown={(event) => event.stopPropagation()} onPointerDown={(event) => event.stopPropagation()}>
            <Popover
                open={open}
                onOpenChange={setPickerOpen}
                trigger="click"
                placement="bottomLeft"
                arrow={false}
                content={content}
                classNames={{
                    root: cn("canvas-model-picker-popover", "creation-model-picker-popover", popoverClassName),
                    container: cn("canvas-composer-popover-surface", "creation-model-picker-surface"),
                    content: "canvas-composer-popover-content",
                }}
            >
                <button
                    ref={triggerRef}
                    type="button"
                    className={cn("canvas-composer-model-picker", fullWidth ? "w-full" : "min-w-36 max-w-full", className)}
                    disabled={!options.length && !onMissingConfig}
                    aria-haspopup="listbox"
                    aria-expanded={open}
                    aria-label={triggerLabel}
                    title={current ? pickerModelOptionLabel(config, current, showConfiguredModelName) : options.length ? placeholder : "配置模型渠道与 API Key 后即可选择模型"}
                    onKeyDown={handleTriggerKeyDown}
                >
                    <span className="canvas-model-picker-label flex min-w-0 items-center gap-1.5">
                        {triggerLogo ? (
                            <span className="canvas-model-picker-trigger-icon">
                                <ModelLogo icon={triggerLogo} size={16} />
                            </span>
                        ) : null}
                        <span className="min-w-0 flex-1 truncate">{triggerLabel}</span>
                    </span>
                    {!options.length && onMissingConfig ? (
                        <Plus className="canvas-model-picker-chevron" aria-hidden="true" />
                    ) : (
                        <ChevronDown className={cn("canvas-model-picker-chevron", open && "is-open")} aria-hidden="true" />
                    )}
                </button>
            </Popover>
        </div>
    );
}

function emptyModelLabel(config: AiConfig, capability?: ModelCapability) {
    const label = capability === "image" ? "生图" : capability === "video" ? "视频" : capability === "text" ? "文本" : capability === "audio" ? "音频" : "";
    if (capability && config.models.length) return `暂无支持当前输入的${label}模型`;
    return config.models.length ? `暂无匹配的${label}模型` : "还没有连接模型，配置 API Key 后即可生成";
}

function ModelLabel({
    config,
    model,
    showConfiguredModelName,
    showIcon = false,
}: {
    config: AiConfig;
    model: string;
    showConfiguredModelName: boolean;
    showIcon?: boolean;
}) {
    const logoIcon = showIcon ? pickerLogoIcon(config, model) : "";
    return (
        <span className="canvas-model-picker-option-content flex w-full min-w-0 items-center overflow-hidden">
            {logoIcon ? <ModelLogo icon={logoIcon} size={20} className="canvas-model-picker-option-logo" /> : null}
            <span className="canvas-model-picker-option-copy flex min-w-0 flex-1 flex-col">
                <span className="canvas-model-picker-option-name block min-w-0 truncate text-[var(--fs-label)] font-medium leading-none">
                    {pickerModelDisplayName(config, model, showConfiguredModelName)}
                </span>
            </span>
        </span>
    );
}

/** 模型 logo：后台配置优先，没配则按厂商标识兜底，保证选择器不出现空白图标位。 */
function pickerLogoIcon(config: AiConfig, value?: string) {
    if (!value) return "";
    return modelIcon(config, value) || modelBrandIconId(modelOptionName(value));
}

function pickerModelDisplayName(config: AiConfig, model: string, showConfiguredModelName: boolean) {
    return showConfiguredModelName ? configuredModelDisplayName(config, model) : modelDisplayName(config, model);
}

function pickerModelOptionLabel(config: AiConfig, model: string, showConfiguredModelName: boolean) {
    const displayName = showConfiguredModelName ? configuredModelDisplayName(config, model) : modelDisplayName(config, model);
    const channel = resolveModelChannel(config, model);
    return channel.scope === "system" ? displayName : `${displayName}（${channel.name}）`;
}


export function ModelIcon({ config, model, icon }: { config?: AiConfig; model?: string; icon?: string }) {
    return <ModelLogo icon={icon || (config && model ? pickerLogoIcon(config, model) : "")} size={14} className="opacity-80" />;
}
