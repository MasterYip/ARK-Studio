// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
//
// ARK Studio long-lived DSH headless stream bridge (T-0493).
// Self-contained ESM Cordis plugin (zero external npm imports) loaded via
// `dsh headless --patch <dsh_stream_patch.yml>`.
//
// Stdin NDJSON protocol:
//   {"type":"prompt","text":"..."}  -> agent.followup(...)
//   {"type":"steer","text":"..."}   -> agent.steer(...) (next-step mid-turn injection)
//   {"type":"cancel"}               -> agent.cancel({ kind: 'user' })
//   EOF                             -> wait for active turn, flush session, exit(0)
//
// Stdout NDJSON protocol (matches @deepseek-ai/dsh-headless `--json` schema):
//   session, status, thinking, text, tool_call, tool_result, error, final,
//   plus `job` lifecycle records for background/promoted jobs (T-0821):
//   {"type":"job","phase":"registered", ...}
//   {"type":"job","phase":"settled", ...}

import { randomUUID } from 'node:crypto'
import { createInterface } from 'node:readline'

export const name = 'ark-dsh-stream'
export const inject = ['agentDefaultModel', 'agents', 'sessions']

const MAX_STRING_BYTES = 8 * 1024
const MAX_EVENT_BYTES = 32 * 1024
const MAX_DEPTH = 64

function deepFreeze(value) {
  if (value === null || typeof value !== 'object' || Object.isFrozen(value)) return value
  Object.freeze(value)
  for (const item of Object.values(value)) deepFreeze(item)
  return value
}

function makeUserMessage(text) {
  return deepFreeze({
    id: randomUUID(),
    role: 'user',
    content: [{ type: 'text', text }],
    source: { kind: 'user' },
  })
}

function truncateUtf8(text, maxBytes) {
  const buf = Buffer.from(text, 'utf8').subarray(0, maxBytes)
  const decoded = buf.toString('utf8')
  return decoded.endsWith('\uFFFD') ? decoded.slice(0, -1) : decoded
}

function boundKey(key, maxBytes, state) {
  if (Buffer.byteLength(key, 'utf8') <= maxBytes) return key
  state.truncated = true
  return truncateUtf8(key, maxBytes)
}

function boundValue(value, maxBytes, state, depth = 0) {
  if (typeof value === 'string') {
    if (Buffer.byteLength(value, 'utf8') <= maxBytes) return value
    state.truncated = true
    return truncateUtf8(value, maxBytes)
  }
  if (Array.isArray(value)) {
    if (depth >= MAX_DEPTH) {
      state.truncated = true
      return '[truncated: depth]'
    }
    return value.map(item => boundValue(item, maxBytes, state, depth + 1))
  }
  if (value !== null && typeof value === 'object') {
    if (depth >= MAX_DEPTH) {
      state.truncated = true
      return '[truncated: depth]'
    }
    const bounded = Object.create(null)
    for (const [k, v] of Object.entries(value)) {
      bounded[boundKey(k, maxBytes, state)] = boundValue(v, maxBytes, state, depth + 1)
    }
    return bounded
  }
  return value
}

function boundJsonLine(event, maxStringBytes = MAX_STRING_BYTES, maxEventBytes = MAX_EVENT_BYTES) {
  const limit = maxEventBytes - 1
  const state = { truncated: false }
  const bounded = boundValue(event, maxStringBytes, state)
  if (state.truncated) bounded.truncated = true
  const line = JSON.stringify(bounded)
  if (Buffer.byteLength(line, 'utf8') <= limit) return line
  const scalars = Object.create(null)
  for (const [k, v] of Object.entries(bounded)) {
    if (v === null || typeof v !== 'object') scalars[k] = v
  }
  scalars.truncated = true
  const short = JSON.stringify(scalars)
  if (Buffer.byteLength(short, 'utf8') <= limit) return short
  return JSON.stringify({ type: bounded.type, truncated: true })
}

function parseArguments(raw) {
  if (typeof raw !== 'string' || raw === '') return {}
  let nonFinite = false
  try {
    const parsed = JSON.parse(raw, (_k, v) => {
      if (typeof v === 'number' && !Number.isFinite(v)) nonFinite = true
      return v
    })
    return nonFinite ? raw : parsed
  } catch {
    return raw
  }
}

function resultText(blocks) {
  if (!Array.isArray(blocks)) return ''
  let out = ''
  for (const block of blocks) {
    if (block && block.type === 'text' && typeof block.text === 'string') out += block.text
  }
  return out
}

// DSH registers every bash/pwsh/terminal/workflow invocation as a job and
// publishes durable `job/registered` / `job/settled` Session events. Foreground
// commands register and settle inside one tool result, so only jobs explicitly
// started with run_in_background (or promoted to the background when a
// foreground call times out) are forwarded. The ARK transcript parser turns
// these records into running background tasks and settles them on job/settled.
export function createJobTracker(emit) {
  const callBackground = new Map()
  const pendingJobs = new Map()
  const activeJobs = new Map()

  function emitJob(phase, base, extra) {
    const event = {
      type: 'job',
      phase,
      jobId: base.jobId,
      kind: base.kind,
      label: base.label,
    }
    if (base.startedAt !== undefined) event.startedAt = base.startedAt
    if (base.toolCall !== undefined) event.toolCall = base.toolCall
    if (extra !== undefined) Object.assign(event, extra)
    emit(event)
  }

  function rememberCall(callId, input) {
    if (typeof callId !== 'string' || callId === '') return
    const background = input !== null && typeof input === 'object' && input.run_in_background === true
    callBackground.set(callId, background)
  }

  function onJobRegistered(data) {
    if (data === null || typeof data !== 'object') return
    const jobId = typeof data.jobId === 'string' ? data.jobId : ''
    if (jobId === '') return
    const tc = data.toolCall !== null && typeof data.toolCall === 'object' ? data.toolCall : undefined
    let toolCall
    if (tc !== undefined) {
      toolCall = {}
      if (typeof tc.callId === 'string' && tc.callId !== '') toolCall.callId = tc.callId
      if (typeof tc.rootCallId === 'string' && tc.rootCallId !== '') toolCall.rootCallId = tc.rootCallId
      if (Object.keys(toolCall).length === 0) toolCall = undefined
    }
    const background = (toolCall?.callId !== undefined && callBackground.get(toolCall.callId) === true)
      || (toolCall?.rootCallId !== undefined && callBackground.get(toolCall.rootCallId) === true)
    const base = {
      jobId,
      kind: typeof data.kind === 'string' ? data.kind : '',
      label: typeof data.label === 'string' ? data.label : '',
    }
    if (typeof data.startedAt === 'number') base.startedAt = data.startedAt
    if (toolCall !== undefined) base.toolCall = toolCall
    if (background) {
      activeJobs.set(jobId, base)
      emitJob('registered', base)
    } else {
      pendingJobs.set(jobId, base)
    }
  }

  function onToolResult(callId, result) {
    if (typeof callId !== 'string' || callId === '') return
    if (typeof result === 'string' && result !== '') {
      const match = /(?:moved to|started) background job ([A-Za-z0-9_.:-]+)/.exec(result)
      if (match !== null && pendingJobs.has(match[1])) {
        const base = pendingJobs.get(match[1])
        pendingJobs.delete(match[1])
        activeJobs.set(match[1], base)
        emitJob('registered', base)
      }
    }
    callBackground.delete(callId)
  }

  function onJobSettled(data) {
    if (data === null || typeof data !== 'object') return
    const jobId = typeof data.jobId === 'string' ? data.jobId : ''
    if (jobId === '') return
    if (pendingJobs.has(jobId)) {
      pendingJobs.delete(jobId)
      return
    }
    const base = activeJobs.get(jobId)
    if (base === undefined) return
    activeJobs.delete(jobId)
    const extra = {
      status: typeof data.status === 'string' ? data.status : 'completed',
    }
    if (typeof data.finishedAt === 'number') extra.finishedAt = data.finishedAt
    if (typeof data.cause === 'string') extra.cause = data.cause
    if (typeof data.detail === 'string') extra.detail = data.detail
    if (typeof data.producerReported === 'boolean') extra.producerReported = data.producerReported
    emitJob('settled', base, extra)
  }

  // A graceful stdin EOF/process teardown kills owned jobs before DSH can
  // persist their settlements; tell ARK so the transcript does not keep them
  // running across a resume.
  function settleActiveTeardown() {
    for (const base of activeJobs.values()) {
      emitJob('settled', base, { status: 'killed', cause: 'teardown', finishedAt: Date.now() })
    }
    activeJobs.clear()
    pendingJobs.clear()
    callBackground.clear()
  }

  return { rememberCall, onJobRegistered, onToolResult, onJobSettled, settleActiveTeardown }
}

// DSH subagent lifecycle (T-0831). The root Session persists
// `subagent/catalog` facts (childId <-> name/label) and emits the Cordis
// `subagent/end` edge when a published child settles; the parent's durable
// `user/message` with source.kind === "subagent-settled" is the same
// settlement claimed at the parent's next step. Forward both so ARK can settle
// finished children immediately instead of waiting for a model-issued
// `list_agents` snapshot.
export function createSubagentTracker(emit) {
  const children = new Map() // childId -> { name, label, mode }
  const live = new Set()
  const ended = new Map() // childId -> true until its settlement notice is consumed

  function entryFor(childId) {
    return typeof childId === 'string' && childId !== '' ? children.get(childId) : undefined
  }

  function emitSubagent(phase, childId, extra) {
    const entry = entryFor(childId)
    const event = { type: 'subagent', phase, childId }
    if (entry?.name) event.name = entry.name
    if (extra !== undefined) Object.assign(event, extra)
    emit(event)
  }

  function seedCatalog(data) {
    if (data === null || typeof data !== 'object') return
    const childId = typeof data.childId === 'string' ? data.childId : ''
    if (childId === '') return
    const name = typeof data.name === 'string' ? data.name : ''
    const label = typeof data.label === 'string' ? data.label : ''
    const mode = typeof data.mode === 'string' ? data.mode : ''
    children.set(childId, { name, label, mode })
  }

  function onCatalog(data) {
    if (data === null || typeof data !== 'object') return
    const childId = typeof data.childId === 'string' ? data.childId : ''
    if (childId === '') return
    const name = typeof data.name === 'string' ? data.name : ''
    const label = typeof data.label === 'string' ? data.label : ''
    const mode = typeof data.mode === 'string' ? data.mode : ''
    children.set(childId, { name, label, mode })
    live.add(childId)
    const event = { type: 'subagent', phase: 'registered', childId }
    if (name !== '') event.name = name
    if (label !== '') event.label = label
    if (mode !== '') event.mode = mode
    emit(event)
  }

  // `subagent/start` fires before the new child's catalog append, so it only
  // reactivates an already cataloged continuable child; the initial start is
  // covered by the caller's `subagent` tool_call/tool_result.
  function onStart(info) {
    if (info === null || typeof info !== 'object') return
    const childId = typeof info.id === 'string' ? info.id : ''
    const entry = entryFor(childId)
    if (entry === undefined || entry.name === '') return
    live.add(childId)
    ended.delete(childId)
    emit({ type: 'subagent', phase: 'started', childId, name: entry.name })
  }

  function onEnd(info) {
    if (info === null || typeof info !== 'object') return
    const childId = typeof info.id === 'string' ? info.id : ''
    if (childId === '' || !children.has(childId)) return
    live.delete(childId)
    const event = { source: 'lifecycle' }
    if (typeof info.stopReason === 'string' && info.stopReason !== '') event.stopReason = info.stopReason
    ended.set(childId, true)
    emitSubagent('settled', childId, event)
  }

  function onUserMessage(message) {
    if (message === null || typeof message !== 'object') return
    const source = message.source
    if (source === null || typeof source !== 'object' || source.kind !== 'subagent-settled') return
    const childId = typeof source.senderSessionId === 'string' ? source.senderSessionId : ''
    if (childId === '') return
    if (ended.delete(childId)) return // lifecycle edge already reported this settlement
    live.delete(childId)
    const event = { source: 'notice' }
    if (typeof source.stopReason === 'string' && source.stopReason !== '') event.stopReason = source.stopReason
    if (typeof source.summary === 'string' && source.summary !== '') event.summary = source.summary
    emitSubagent('settled', childId, event)
  }

  function settleActiveTeardown() {
    for (const childId of live) {
      const entry = entryFor(childId)
      const event = { source: 'teardown', stopReason: 'aborted' }
      if (entry?.name) event.name = entry.name
      emit({ type: 'subagent', phase: 'settled', childId, ...event })
    }
    live.clear()
    ended.clear()
  }

  return { seedCatalog, onCatalog, onStart, onEnd, onUserMessage, settleActiveTeardown }
}

function streamUsage(stream) {
  if (!Array.isArray(stream)) return undefined
  for (let i = stream.length - 1; i >= 0; i -= 1) {
    const rec = stream[i]
    if (rec && rec.type === 'chunk' && rec.chunk && rec.chunk.type === 'usage') {
      return rec.chunk.usage
    }
  }
  return undefined
}

function addUsage(state, next) {
  if (next === undefined) return { usage: state.usage, complete: false }
  if (state.usage === undefined) return { usage: next, complete: state.complete }
  const total = state.usage
  const sum = (a, b) => (a === undefined || b === undefined ? undefined : a + b)
  const totalTokens = sum(total.totalTokens, next.totalTokens)
  const cacheReadTokens = sum(total.cacheReadTokens, next.cacheReadTokens)
  const cacheWriteTokens = sum(total.cacheWriteTokens, next.cacheWriteTokens)
  const reasoningTokens = sum(total.reasoningTokens, next.reasoningTokens)
  return {
    usage: {
      inputTokens: total.inputTokens + next.inputTokens,
      outputTokens: total.outputTokens + next.outputTokens,
      ...(totalTokens === undefined ? {} : { totalTokens }),
      ...(cacheReadTokens === undefined ? {} : { cacheReadTokens }),
      ...(cacheWriteTokens === undefined ? {} : { cacheWriteTokens }),
      ...(reasoningTokens === undefined ? {} : { reasoningTokens }),
    },
    complete: state.complete,
  }
}

function* liveEvents(session) {
  const length = session.seq
  for (let seq = 0; seq < length; seq += 1) {
    const event = session.eventAt(seq)
    if (event === undefined) {
      throw new Error(`headless adoption cannot read seq ${String(seq)} below captured length ${String(length)}`)
    }
    yield event
  }
}

function currentPreset(header, events, sessionId) {
  let preset = header.agentPreset
  for (const event of events) {
    if (!event || event.type !== 'agent-preset/selected') continue
    const selected = event.data?.agentPreset
    if (typeof selected !== 'string' || selected === '') {
      throw new Error(`session "${sessionId}" records a malformed agent-preset/selected event and cannot be adopted`)
    }
    preset = selected
  }
  return preset
}

function assertAdoptable(header, events, sessionId, cwd) {
  const preset = currentPreset(header, events, sessionId)
  if (preset !== undefined) {
    throw new Error(`session "${sessionId}" runs under agent preset "${preset}", which the headless runner does not compose`)
  }
  if (header.origin === 'subagent') {
    throw new Error(`session "${sessionId}" is a subagent session and cannot be driven directly`)
  }
  if (header.cwd === undefined) {
    throw new Error(`session "${sessionId}" recorded no working directory, so it cannot be adopted`)
  }
  if (header.cwd !== cwd) {
    throw new Error(`session "${sessionId}" was recorded in "${header.cwd}", not "${cwd}"`)
  }
}

async function resolveAgent(ctx, agents, sessionId, agentOptions, setup, cwd) {
  if (ctx.get('sessionPersistence') === undefined) {
    throw new Error('headless --session-id requires the sessionPersistence service; the Session would not survive this process')
  }
  const query = ctx.get('sessionQuery')
  if (query === undefined) {
    throw new Error('headless --session-id requires the sessionQuery service; dsh-base provides it')
  }
  const live = agents.get(sessionId)
  if (live !== undefined) {
    assertAdoptable(live.session.header, liveEvents(live.session), sessionId, cwd)
    throw new Error(`session "${sessionId}" is live in this process, so the stream runner cannot own an exclusive run interval`)
  }
  try {
    const observation = await query.observeSession(sessionId)
    try {
      assertAdoptable(observation.header, observation.events, sessionId, cwd)
    } finally {
      observation?.[Symbol.dispose]?.()
    }
    const { agent } = await agents.resume({ resumeSessionId: sessionId, agentOptions, setup })
    assertAdoptable(agent.session.header, liveEvents(agent.session), sessionId, cwd)
    return agent
  } catch (error) {
    if (error && typeof error === 'object' && error.code === 'SESSION_QUERY_SESSION_NOT_FOUND') {
      throw new Error(`session "${sessionId}" does not exist; omit --session-id to start a new Session`)
    }
    throw error
  }
}

function summarize(session, firstSeq) {
  let started = false
  let text = ''
  let reason
  const length = session.seq
  for (let seq = firstSeq; seq < length; seq += 1) {
    const event = session.eventAt(seq)
    if (event === undefined) {
      throw new Error(`headless summary cannot read seq ${String(seq)} below captured length ${String(length)}`)
    }
    if (event.type === 'turn/start') {
      started = true
      reason = undefined
      continue
    }
    if (!started) continue
    if (event.type === 'assistant/message') {
      const joined = event.data.message.content
        .filter(block => block.type === 'text')
        .map(block => block.text)
        .join('')
      if (joined !== '') text = joined
    }
    if (event.type === 'turn/end') reason = event.data.reason
  }
  return { text, reason }
}

function writeLine(event) {
  process.stdout.write(`${boundJsonLine(event)}\n`)
}

function writeRaw(line) {
  process.stdout.write(`${line}\n`)
}

function failFatal(exit, error) {
  const message = error instanceof Error ? error.message : String(error)
  writeLine({ type: 'error', message })
  process.stderr.write(`dsh: ${message}\n`)
  exit(1)
}

async function run(ctx, config, exit) {
  await ctx.get('loader')?.await()
  const agents = ctx.get('agents')
  const defaultModel = ctx.get('agentDefaultModel')
  const sessions = ctx.get('sessions')
  if (agents === undefined || defaultModel === undefined || sessions === undefined) return

  const startup = ctx.get('headlessStartup')
  const sessionIdCfg = config?.sessionId ?? startup?.sessionId
  if (sessionIdCfg !== undefined && String(sessionIdCfg).trim() === '') {
    throw new Error('ark-dsh-stream: sessionId must not be blank')
  }

  const permissionMode = startup?.permissionMode ?? config?.permissionMode
  const approvalPolicy = startup?.approvalPolicy ?? config?.approvalPolicy
  const approval = ctx.get('approval')
  const permissions = ctx.get('permissionPresets')
  if (permissionMode !== undefined) {
    if (permissions === undefined) throw new Error('headless --permission-mode requires the permissionPresets service')
    permissions.resolve(permissionMode)
  }
  if (approvalPolicy !== undefined && approval === undefined) {
    throw new Error('headless --approval-policy requires the approval service')
  }
  const requestedRoots = startup?.additionalWritableRoots
  if (Array.isArray(requestedRoots) && requestedRoots.length > 0) {
    const policy = ctx.get('sandboxPolicy')
    if (policy === undefined || requestedRoots.some(root => !policy.additionalWritableRoots?.includes(root))) {
      throw new Error('headless --add-dir requires the sandbox-policy row to include headlessStartup.additionalWritableRoots; check the profile overlays')
    }
  }

  const selection = defaultModel.currentSelection()
  const agentOptions = { ...selection }
  const setup = (_agentCtx, agent) => {
    if (sessionIdCfg !== undefined) {
      const previous = agent.model.current()
      const configured = { ...selection }
      if (configured.reasoningEffort === undefined && previous !== undefined
        && previous.provider === configured.provider && previous.model === configured.model
        && previous.reasoningEffort !== undefined) {
        configured.reasoningEffort = previous.reasoningEffort
      }
      agent.model.select(configured)
    }
  }

  const resolvedSessionId = sessionIdCfg ?? `session-${randomUUID()}`
  const fsSvc = ctx.get('fs')
  const cwd = fsSvc === undefined ? process.cwd() : fsSvc.processPath(await fsSvc.resolve('.'))
  const agent = sessionIdCfg === undefined
    ? (await agents.create({ sessionId: resolvedSessionId, meta: { cwd }, agentOptions, setup })).agent
    : await resolveAgent(ctx, agents, resolvedSessionId, agentOptions, setup, cwd)
  await agent.whenIdle()
  if (sessionIdCfg !== undefined) {
    assertAdoptable(agent.session.header, liveEvents(agent.session), resolvedSessionId, cwd)
  }
  if (permissionMode !== undefined && permissions !== undefined) {
    permissions.set(agent.session, permissionMode)
  }
  if (approvalPolicy !== undefined && approval?.overrideOf(agent.session) !== approvalPolicy) {
    agent.session.append('approval/policy', { policy: approvalPolicy })
  }

  let stepUsage = { usage: undefined, complete: true }
  let failure
  let disposed = false
  const jobTracker = createJobTracker(writeLine)
  const subagentTracker = createSubagentTracker(writeLine)
  if (sessionIdCfg !== undefined) {
    for (const event of liveEvents(agent.session)) {
      if (event && event.type === 'subagent/catalog') subagentTracker.seedCatalog(event.data)
    }
  }

  const stopSession = ctx.on('session/event', (session, event) => {
    if (session !== agent.session || disposed) return
    if (event.type === 'turn/end' && failure !== undefined && event.seq >= failure.atOffset) {
      failure = undefined
    }
    switch (event.type) {
      case 'turn/start':
        writeLine({ type: 'status', phase: 'turn_start', turn: event.data.turn })
        return
      case 'step/start':
        writeLine({ type: 'status', phase: 'step_start', turn: event.data.turn, step: event.data.step })
        return
      case 'assistant/attempt':
        stepUsage = addUsage(stepUsage, streamUsage(event.data.stream))
        return
      case 'assistant/message':
        stepUsage = addUsage(stepUsage, event.data.usage ?? streamUsage(event.data.stream))
        for (const block of event.data.message.content) {
          if (block.type === 'reasoning') writeLine({ type: 'thinking', text: block.text })
          else if (block.type === 'text') writeLine({ type: 'text', text: block.text })
        }
        return
      case 'step/end': {
        const { usage, complete } = stepUsage
        stepUsage = { usage: undefined, complete: true }
        writeLine({
          type: 'status',
          phase: 'step_end',
          turn: event.data.turn,
          step: event.data.step,
          ...(complete && usage !== undefined ? { usage } : {}),
        })
        return
      }
      case 'turn/end':
        writeLine({ type: 'status', phase: 'turn_end', turn: event.data.turn, reason: event.data.reason })
        return
      case 'tool/call': {
        const input = parseArguments(event.data.arguments)
        jobTracker.rememberCall(event.data.callId, input)
        writeLine({
          type: 'tool_call',
          callId: event.data.callId,
          tool: event.data.name,
          input,
        })
        return
      }
      case 'tool/result': {
        if (event.surfaceOp !== 'append') return
        const message = event.data.message
        const text = resultText(message.content)
        // A promoted foreground bash call names its job only in the result;
        // surface its registration before the tool_result so the parser can
        // associate it with this call.
        jobTracker.onToolResult(message.toolCallId, text)
        writeLine({
          type: 'tool_result',
          callId: message.toolCallId,
          status: message.isError === true ? 'error' : 'completed',
          result: text,
          ...(event.data.error === undefined ? {} : { error: event.data.error }),
        })
        return
      }
      case 'job/registered':
        jobTracker.onJobRegistered(event.data)
        return
      case 'job/settled':
        jobTracker.onJobSettled(event.data)
        return
      case 'subagent/catalog':
        subagentTracker.onCatalog(event.data)
        return
      case 'user/message':
        subagentTracker.onUserMessage(event.data)
        return
      default:
        return
    }
  })

  const stopSubagentStart = ctx.on('subagent/start', (info) => {
    if (!disposed) subagentTracker.onStart(info)
  })

  const stopSubagentEnd = ctx.on('subagent/end', (info) => {
    if (!disposed) subagentTracker.onEnd(info)
  })

  const stopErrors = ctx.on('agent/error', ({ agent: subject, error }) => {
    if (subject === agent) failure = { error, atOffset: agent.session.seq }
  })

  let watching = false
  let flushing = false
  let turnFirstSeq = agent.session.seq
  let nextTurnFirstSeq
  let watchPromise = Promise.resolve()
  let closing = false

  async function watchQuiescence() {
    const subagents = ctx.get('subagents')
    try {
      while (true) {
        await agent.whenIdle()
        const idleSeq = agent.session.seq
        if (!await subagents?.waitForTreeWork(agent)
          && agent.status === 'idle' && agent.session.seq === idleSeq) break
      }
      flushing = true
      await sessions.flush(agent.session)
      const outcome = summarize(agent.session, turnFirstSeq)
      if (failure !== undefined && outcome.reason?.kind !== 'error') {
        const msg = failure.error instanceof Error ? failure.error.message : String(failure.error)
        writeLine({ type: 'error', message: msg })
        process.stderr.write(`dsh: ${msg}\n`)
        writeRaw(JSON.stringify({
          type: 'final',
          sessionId: agent.id,
          reason: { kind: 'error', error: { code: 'ERROR', message: msg } },
          text: outcome.text,
        }))
      } else {
        writeRaw(JSON.stringify({
          type: 'final',
          sessionId: agent.id,
          reason: outcome.reason ?? null,
          text: outcome.text,
        }))
        if (outcome.reason?.kind === 'error') {
          const code = outcome.reason.error?.code ?? 'ERROR'
          const msg = outcome.reason.error?.message ?? 'DSH turn failed'
          process.stderr.write(`dsh: ${code}: ${msg}\n`)
        }
      }
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err)
      writeLine({ type: 'error', message: msg })
      process.stderr.write(`dsh: ${msg}\n`)
      writeRaw(JSON.stringify({
        type: 'final',
        sessionId: agent.id,
        reason: { kind: 'error', error: { code: 'ERROR', message: msg } },
        text: '',
      }))
    } finally {
      flushing = false
      watching = false
      if (!disposed && (nextTurnFirstSeq !== undefined || agent.status !== 'idle' || agent.inbox.hasPending)) {
        turnFirstSeq = nextTurnFirstSeq ?? agent.session.seq
        nextTurnFirstSeq = undefined
        failure = undefined
        watching = true
        watchPromise = watchQuiescence()
      }
    }
  }

  function submitMessage(kind, text) {
    if (disposed) return
    const msg = makeUserMessage(text)
    if (!watching) {
      turnFirstSeq = agent.session.seq
      failure = undefined
    } else if (flushing && nextTurnFirstSeq === undefined) {
      nextTurnFirstSeq = agent.session.seq
    }
    if (kind === 'steer') {
      agent.steer(msg)
    } else {
      agent.followup(msg)
    }
    if (!watching) {
      watching = true
      watchPromise = watchQuiescence()
    }
  }

  // Emit opening session event once the agent is mounted and listeners are live.
  writeLine({ type: 'session', sessionId: agent.id, cwd })

  const rl = createInterface({ input: process.stdin, crlfDelay: Infinity })

  const cleanup = () => {
    if (disposed) return
    try {
      jobTracker.settleActiveTeardown()
    } catch {
      // stdout may already be closed during forced process teardown
    }
    try {
      subagentTracker.settleActiveTeardown()
    } catch {
      // stdout may already be closed during forced process teardown
    }
    disposed = true
    rl.close()
    stopErrors()
    stopSubagentStart()
    stopSubagentEnd()
    stopSession()
  }
  ctx.on('dispose', cleanup)

  rl.on('line', (rawLine) => {
    const trimmed = rawLine.trim()
    if (trimmed === '' || disposed) return
    let cmd
    try {
      cmd = JSON.parse(trimmed)
    } catch {
      process.stderr.write('dsh: ark-dsh-stream: ignoring invalid JSON input line\n')
      return
    }
    if (!cmd || typeof cmd !== 'object') return
    switch (cmd.type) {
      case 'prompt':
        if (typeof cmd.text === 'string' && cmd.text.trim() !== '') {
          submitMessage('prompt', cmd.text)
        }
        break
      case 'steer':
        if (typeof cmd.text === 'string' && cmd.text.trim() !== '') {
          submitMessage('steer', cmd.text)
        }
        break
      case 'cancel':
        if (agent.status !== 'idle') {
          agent.cancel({ kind: 'user' })
        }
        break
      default:
        break
    }
  })

  rl.on('close', () => {
    if (closing || disposed) return
    closing = true
    void (async () => {
      try {
        // Wait for any in-flight turn (including prompts written right before EOF).
        while (watching) {
          await watchPromise
        }
        await sessions.flush(agent.session)
      } catch (err) {
        const msg = err instanceof Error ? err.message : String(err)
        process.stderr.write(`dsh: ${msg}\n`)
      } finally {
        cleanup()
        exit(0)
      }
    })()
  })
}

export function apply(ctx, config) {
  const exit = ctx.get('appExit')
  if (exit === undefined) {
    throw new Error('ark-dsh-stream: the launcher must provide ctx.appExit before the tree mounts')
  }
  void run(ctx, config, exit).catch(error => failFatal(exit, error))
}
