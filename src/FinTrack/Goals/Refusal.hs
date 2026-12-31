-- | Why the rules of the plans refuse a change.
module FinTrack.Goals.Refusal
  ( Refusal (..)
  )
where

import Data.Text (Text)

-- | Every reason.
data Refusal
  = -- | The owner has no such thing.
    NotFound
  | -- | The names of the fields that are not valid, never their values.
    Invalid [Text]
  | -- | The goal has nothing left to save.
    GoalCompleted
  | -- | The saved amount changed since the person read the goal.
    GoalChanged
  | -- | The same request was recorded with other values.
    AlreadySent
  | -- | No earlier month has a limit that this one lacks.
    NothingToCopy
  deriving stock (Eq, Show)
