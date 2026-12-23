"use client";
import { apiFetch } from "@/lib/api-client";

import { useEffect, useState, type FormEvent } from "react";
import Link from "next/link";
import { RefreshCwIcon, ShieldAlertIcon } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";

type Action = { capabilityCode: string; label: string; domain: string; risk: "high" | "critical"; featureFlag: string;
  prerequisites: string[]; approval: string; resultEvidence: string; href: string; available: boolean; missing: string[];
  connectorReady: boolean; permissionReady: boolean; featureEnabled: boolean; capabilityVerified: boolean };
type Job = { id: string; action: string; status: string; lastErrorCode: string | null; completedAt: string | null; updatedAt: string };
type Payload = { actions: Action[]; jobs: Job[]; canConfirmDeviceAdmin?: boolean };

const maintenanceLabels: Record<string, string> = {
  "rtk-calibrate": "网络 RTK 标定",
  "relay-pair": "中继对频",
  "active-project-update": "修改司空项目绑定",
};

function date(value: string | null) { return value ? new Date(value).toLocaleString("zh-CN") : "—"; }

function maintenanceStatus(job: Job) {
  if (job.lastErrorCode === "result_confirmation_timeout") return "结果待核实";
  if (job.lastErrorCode === "operator_confirmed_failure") return "人工确认失败";
  if (job.status === "accepted") return "已受理，等待核实";
  if (job.status === "succeeded") return "执行完成";
  return job.status;
}

function jobResult(job: Job) {
  if (job.lastErrorCode === "result_confirmation_timeout") return "等待人工核实";
  if (job.lastErrorCode === "operator_confirmed_failure") return "已记录核实结果";
  return job.lastErrorCode ?? (job.completedAt ? "已完成" : "等待远端证据");
}

export function DjiFlightHubControlledOperationsPanel({ projectId, connectorId }: { projectId: number; connectorId: string }) {
  const [payload,setPayload]=useState<Payload|null>(null),[loading,setLoading]=useState(false),[error,setError]=useState<string|null>(null);
  const [confirming, setConfirming] = useState<Job | null>(null);
  const [outcome, setOutcome] = useState("");
  const [note, setNote] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [confirmError, setConfirmError] = useState("");
  const connectorEndpoint = `/api/projects/${projectId}/connectors/dji-flighthub/${connectorId}`;
  const load=async()=>{setLoading(true);setError(null);try{const response=await apiFetch(`/api/projects/${projectId}/connectors/dji-flighthub/${connectorId}/controlled-operations`,{cache:"no-store"});
    const data=await response.json() as Payload&{error?:string};if(!response.ok)throw new Error(data.error??"受控操作读取失败");setPayload(data);
  }catch(cause){setError(cause instanceof Error?cause.message:"受控操作读取失败");}finally{setLoading(false);}};
  useEffect(()=>{void load();},[projectId,connectorId]); // eslint-disable-line react-hooks/exhaustive-deps

  function closeConfirmation() {
    setConfirming(null);
    setOutcome("");
    setNote("");
    setConfirmError("");
  }

  async function confirmResult(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!confirming || submitting || !outcome || !note.trim()) return;
    setSubmitting(true);
    setConfirmError("");
    try {
      const response = await apiFetch(`${connectorEndpoint}/device-admin-actions/${confirming.id}/confirm`, {
        method: "POST",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({ outcome, note: note.trim() }),
      });
      if (response.status === 409) {
        await load();
        throw new Error("任务已更新，请关闭弹窗并查看最新结果。");
      }
      if (!response.ok) throw new Error("无法确认结果，请核对权限后重试。");
      closeConfirmation();
      await load();
    } catch (cause) {
      setConfirmError(cause instanceof Error ? cause.message : "结果确认失败。");
    } finally {
      setSubmitting(false);
    }
  }

  return <section className="space-y-3 rounded-lg border p-3">
    <div className="flex flex-wrap items-center justify-between gap-2"><div><h3 className="flex items-center gap-2 text-sm font-medium"><ShieldAlertIcon className="size-4"/>受控操作</h3>
      <p className="mt-1 text-xs text-muted-foreground">根据设备能力、连接状态、账号权限和项目设置提供操作。</p></div>
      <Button disabled={loading} onClick={()=>void load()} size="sm" type="button" variant="ghost"><RefreshCwIcon className={loading?"animate-spin":""}/>刷新</Button></div>
    {error&&<p className="rounded-md bg-destructive/5 p-2 text-xs text-destructive" role="alert">{error}</p>}
    {payload&&<><div className="grid gap-2 lg:grid-cols-2">{payload.actions.map(action=><article className="space-y-2 rounded-md border p-3" key={action.capabilityCode}>
      <div className="flex flex-wrap items-center justify-between gap-2"><div><p className="text-sm font-medium">{action.label}</p><code className="text-[11px] text-muted-foreground">{action.capabilityCode}</code></div>
        <div className="flex gap-1"><Badge variant={action.risk==="critical"?"destructive":"secondary"}>风险：{action.risk}</Badge><Badge variant={action.available?"default":"outline"}>{action.available?"可用":"关闭"}</Badge></div></div>
      <dl className="grid gap-1 text-xs sm:grid-cols-2"><div><dt className="text-muted-foreground">前置条件</dt><dd>{action.prerequisites.join("、")}</dd></div>
        <div><dt className="text-muted-foreground">审批</dt><dd>{action.approval}</dd></div><div><dt className="text-muted-foreground">功能开关</dt><dd><span className="inline-flex max-w-full flex-wrap items-center gap-x-3 gap-y-1"><span><code>{action.featureFlag}</code></span><span>{action.featureEnabled?"已开启":"未开启"}</span></span></dd></div>
        <div><dt className="text-muted-foreground">最终结果</dt><dd>{action.resultEvidence}</dd></div></dl>
      {action.missing.length>0&&<p className="rounded bg-muted/50 p-2 text-xs text-muted-foreground">缺失：{action.missing.join("；")}</p>}
      <Button asChild={action.available} disabled={!action.available} size="sm" type="button" variant="outline">{action.available?<Link href={action.href}>前往操作入口</Link>:<span>操作不可用</span>}</Button>
    </article>)}</div>
      <details className="rounded-md border p-2"><summary className="cursor-pointer text-sm font-medium">最近最终结果 / 待对账（{payload.jobs.length}）</summary>
        <div className="mt-2 overflow-x-auto"><Table><TableHeader><TableRow><TableHead>操作</TableHead><TableHead>状态</TableHead><TableHead>安全结果</TableHead><TableHead>更新时间</TableHead></TableRow></TableHeader>
          <TableBody>{payload.jobs.map(job=>{
            const maintenanceLabel = maintenanceLabels[job.action];
            const canConfirm = payload.canConfirmDeviceAdmin && maintenanceLabel &&
              (job.status === "accepted" || job.lastErrorCode === "result_confirmation_timeout");
            return <TableRow key={job.id}><TableCell>{maintenanceLabel ?? job.action}</TableCell><TableCell><Badge variant={job.status==="failed"||job.status==="blocked"?"destructive":"outline"}>{maintenanceLabel ? maintenanceStatus(job) : job.status}</Badge></TableCell>
              <TableCell>{canConfirm ? <Button size="sm" variant="outline" onClick={()=>setConfirming(job)}>确认结果</Button> : jobResult(job)}</TableCell>
              <TableCell>{date(job.completedAt??job.updatedAt)}</TableCell></TableRow>;
          })}
            {payload.jobs.length===0&&<TableRow><TableCell className="text-center text-muted-foreground" colSpan={4}>暂无受控操作记录。</TableCell></TableRow>}</TableBody></Table></div></details></>}
    <Dialog open={confirming !== null} onOpenChange={open => { if (!open && !submitting) closeConfirmation(); }}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>确认{confirming ? maintenanceLabels[confirming.action] : ""}结果</DialogTitle>
          <DialogDescription>请核对司空或现场记录后填写实际结果。</DialogDescription>
        </DialogHeader>
        <form className="space-y-4" onSubmit={confirmResult}>
          <label className="grid gap-1 text-sm">核实结果
            <select className="h-9 rounded-md border bg-background px-3" value={outcome} onChange={event=>setOutcome(event.target.value)} required disabled={submitting}>
              <option value="">请选择结果</option>
              <option value="succeeded">操作成功</option>
              <option value="failed">操作失败</option>
            </select>
          </label>
          <label className="grid gap-1 text-sm">核实说明
            <Input value={note} onChange={event=>setNote(event.target.value)} maxLength={500} required disabled={submitting} />
          </label>
          {confirmError && <p role="alert" className="text-sm text-destructive">{confirmError}</p>}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={closeConfirmation} disabled={submitting}>取消</Button>
            <Button type="submit" disabled={submitting || !outcome || !note.trim()}>提交 <kbd>Enter</kbd></Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  </section>;
}
