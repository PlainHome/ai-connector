// Compile-time drift check: examples.json is generated from the Go types. If a
// field is renamed, retyped, added, removed or changes optionality on only one
// side, `tsc -b` fails here. Types are matched to examples by name through
// ContractTypes; `Foo_min` holds the minimal example of `Foo` (optional fields
// absent). String-union *values* are checked at runtime in examples.test.ts
// (JSON imports widen literals to `string`).
import examples from './examples.json'
import type { ContractTypes } from './types.ts'

type Examples = Omit<typeof examples, '_enums'>
type ExampleKey = keyof Examples & string
type Base<K extends string> = K extends `${infer B}_min` ? B : K
type FullKey = Exclude<ExampleKey, `${string}_min`>

// Replace string literals with `string`, as a JSON import types them.
type Widen<T> = T extends string
  ? string
  : T extends readonly (infer E)[]
    ? Widen<E>[]
    : T extends object
      ? { [K in keyof T]: Widen<T[K]> }
      : T

type OptionalKeys<T> = { [K in keyof T]-?: object extends Pick<T, K> ? K : never }[keyof T]

// Keys on only one side (records with free keys are skipped). Full examples
// carry every key, optional ones included.
type Diff<J, T> = [T] extends [readonly (infer TE)[]]
  ? [J] extends [readonly (infer JE)[]]
    ? [JE] extends [never] ? never : Diff<JE, TE>
    : 'array'
  : [T] extends [object]
    ? [J] extends [object]
      ? string extends keyof T
        ? never
        :
            | Exclude<keyof Required<T>, keyof J>
            | Exclude<keyof J, keyof T>
            | { [K in keyof J & keyof T]-?: Diff<J[K], NonNullable<T[K]>> }[keyof J & keyof T]
      : 'object'
    : never

// Minimal examples hold only REQUIRED keys: an extra key, or a key that the
// TypeScript type makes optional, is drift.
type MinBad<J, T> = [T] extends [readonly (infer TE)[]]
  ? [J] extends [readonly (infer JE)[]]
    ? [JE] extends [never] ? never : MinBad<JE, TE>
    : 'array'
  : [T] extends [object]
    ? [J] extends [object]
      ? string extends keyof T
        ? never
        :
            | Exclude<keyof J, keyof T>
            | (keyof J & OptionalKeys<T>)
            | { [K in keyof J & keyof T]-?: MinBad<J[K], NonNullable<T[K]>> }[keyof J & keyof T]
      : 'object'
    : never

type Ok<K extends ExampleKey> =
  Base<K> extends keyof ContractTypes
    ? [Examples[K]] extends [Widen<ContractTypes[Base<K>]>]
      ? K extends FullKey
        ? [Diff<Examples[K], ContractTypes[Base<K>]>] extends [never] ? true : Diff<Examples[K], ContractTypes[Base<K>]>
        : [MinBad<Examples[K], ContractTypes[Base<K>]>] extends [never] ? true : MinBad<Examples[K], ContractTypes[Base<K>]>
      : 'type mismatch'
    : 'JSON example has no TS type'

type Results = { [K in ExampleKey]: Ok<K> }
type Bad = { [K in keyof Results as Results[K] extends true ? never : K]: Results[K] }

// Names the drifted example and how, unless every example matches its type.
export const examplesMatchTypes: [keyof Bad] extends [never] ? true : Bad = true

// Coverage, both ways: a TS type with no example, and a JSON example (or `_min`
// of one) with no TS type. Either makes this fail, naming the type.
type NoExample = Exclude<keyof ContractTypes, FullKey>
type NoType = Exclude<Base<ExampleKey>, keyof ContractTypes>
export const everyTypeHasAnExample: [NoExample] extends [never] ? true : { typesWithoutExample: NoExample } = true
export const everyExampleHasAType: [NoType] extends [never] ? true : { examplesWithoutType: NoType } = true
