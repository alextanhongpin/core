# states

## Overview
Validates combinations of conditions, ordered steps, and allowed transitions between states.

See the [README](./README.md) for examples.

## Interface
- Counting checks: `ExactlyN`, `ExactlyOne`, `AtLeastN`, `AtMostN`, `AllOrNone` and `Majority`. [bit.go:ExactlyN] [bit.go:ExactlyOne] [bit.go:AtLeastN] [bit.go:AtMostN] [bit.go:AllOrNone] [bit.go:Majority]
- `NewStep` and `NewStepFunc` create a `Step`, with `Name` and `Check`. [states.go:NewStep] [states.go:NewStepFunc] [states.go:Step] [states.go:Step.Name] [states.go:Step.Check]
- `NewSequence(steps...)` creates a `Sequence`, with `Status`, `IsValid`, `Next`, `CompletedSteps`, `TotalSteps`, `Steps` and `String`. [states.go:NewSequence] [states.go:Sequence] [states.go:Sequence.Status] [states.go:Sequence.IsValid] [states.go:Sequence.Next] [states.go:Sequence.CompletedSteps] [states.go:Sequence.TotalSteps] [states.go:Sequence.Steps] [states.go:Sequence.String]
- `Status` is `Idle`, `Pending`, `Success` or `Failed`; `Status.IsComplete` is true for the last two. [states.go:Status] [states.go:Idle] [states.go:Pending] [states.go:Success] [states.go:Failed] [states.go:Status.IsComplete]
- `NewStateMachine(initial, transitions...)` creates a `StateMachine` from `Transition` values, built with `NewTransition`. [transition.go:NewStateMachine] [transition.go:StateMachine] [transition.go:Transition] [transition.go:NewTransition]
- Move with `Execute`, `ExecuteFunc` or `TransitionTo`. [transition.go:StateMachine.Execute] [transition.go:StateMachine.ExecuteFunc] [transition.go:StateMachine.TransitionTo]
- Inspect with `State`, `CanTransitionTo`, `Available`, `States` and `HasCycle`. [transition.go:StateMachine.State] [transition.go:StateMachine.CanTransitionTo] [transition.go:StateMachine.Available] [transition.go:StateMachine.States] [transition.go:StateMachine.HasCycle]
- Extend with `AddTransition` and `AddListener` (a `Listener`). [transition.go:StateMachine.AddTransition] [transition.go:StateMachine.AddListener] [transition.go:Listener]
- `ErrUnknownTransition` and `ErrInvalidTransition` are the wrapped errors. [transition.go:ErrUnknownTransition] [transition.go:ErrInvalidTransition]

## Invariants
- A sequence is `Failed` when a later step is done before an earlier one; an empty sequence is `Success`. [states.go:Sequence.Status]
- Methods that check step conditions evaluate each condition once per call. [states.go:Sequence.eval]
- State changes only along declared transitions, including self-transitions. [transition.go:StateMachine.TransitionTo] [transition.go:StateMachine.Execute]
- `ExecuteFunc` changes state only if `fn` succeeds, and checks the transition again afterwards. [transition.go:StateMachine.ExecuteFunc]
- `fn` can succeed and the transition still fail if another goroutine moved the state, so `fn` should be safe to repeat or undo. [transition.go:StateMachine.ExecuteFunc]
- A `StateMachine` is safe for concurrent use, and listeners may call its methods. [transition.go:StateMachine] [transition.go:StateMachine.apply]

## Side Effects
- State is kept in memory only. [transition.go:StateMachine]
- Listeners run synchronously in the caller's goroutine after the state changes and the lock is released. [transition.go:StateMachine.apply]

## Verification
- Run from the `types` directory: `go test ./states`
