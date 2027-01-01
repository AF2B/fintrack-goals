-- | Goals: what a person wants to save, and how close each one is.
module FinTrack.Goals.Goal
  ( -- * Kinds
    Kind (..)
  , kindCode
  , parseKind

    -- * Plans
  , Draft (..)
  , Plan (..)
  , check
  , checkDeadline
  , Goal (..)
  , NewGoal (..)

    -- * Contributions
  , Contribution (..)
  , accept

    -- * Progress
  , Status (..)
  , Progress (..)
  , progressOf
  , Summary (..)
  , summarize
  )
where

import Data.Aeson (FromJSON (..), ToJSON (..), object, withText, (.=))
import Data.Aeson.Types (Pair)
import Data.List (find)
import Data.Map.Strict (Map)
import Data.Map.Strict qualified as Map
import Data.Maybe (isJust)
import Data.Text (Text)
import Data.Text qualified as Text
import Data.UUID.Types (UUID)
import FinTrack.Calendar (Date, Month)
import FinTrack.Calendar qualified as Calendar
import FinTrack.Goals.Refusal (Refusal (..))
import FinTrack.Money (BasisPoints (..), Cents)
import FinTrack.Money qualified as Money

-- | Why a person saves money.
data Kind
  = Reserve
  | Purchase
  | Debt
  | Investment
  deriving stock (Bounded, Enum, Eq, Show)

-- | The code of a kind in the database and in the requests.
kindCode :: Kind -> Text
kindCode = \case
  Reserve -> "reserva"
  Purchase -> "compra"
  Debt -> "divida"
  Investment -> "investimento"

-- | Reads what 'kindCode' writes.
parseKind :: Text -> Maybe Kind
parseKind code = find ((== code) . kindCode) [minBound ..]

-- | What a person wrote about a goal, before any check.
data Draft = Draft
  { name :: Text
  , kind :: Maybe Kind
  , target :: Cents
  , saved :: Cents
  , monthly :: Cents
  , deadline :: Maybe Month
  }

-- | The content of a goal. A new one comes from 'check'; the storage only repeats what
-- was checked before.
data Plan = Plan
  { name :: Text
  , kind :: Kind
  , target :: Cents
  , saved :: Cents
  -- ^ never above the target
  , monthly :: Cents
  -- ^ how much the person intends to save every month
  , deadline :: Maybe Month
  }
  deriving stock (Eq, Show)

-- | Accepts the content of a goal, without the spaces around its name. A past deadline is
-- accepted here: see 'checkDeadline'.
check
  :: Draft
  -> Either [Text] Plan
  -- ^ the names of the invalid fields, or the content
check draft = case (draft.kind, invalid) of
  (Just kind, []) ->
    Right
      Plan
        { name
        , kind
        , target = draft.target
        , saved = draft.saved
        , monthly = draft.monthly
        , deadline = draft.deadline
        }
  _ -> Left invalid
 where
  name = Text.strip draft.name
  invalid =
    [ field
    | (field, isValid) <-
        [ ("name", isText name)
        , ("kind", isJust draft.kind)
        , ("target_cents", isAmount draft.target)
        ,
          ( "saved_cents"
          , draft.saved >= Money.zero && (draft.saved <= draft.target || not (isAmount draft.target))
          )
        , ("monthly_cents", draft.monthly >= Money.zero && draft.monthly <= Money.maximumAmount)
        ]
    , not isValid
    ]

maximumNameLength :: Int
maximumNameLength = 100

-- | The database keeps every letter but one, which no keyboard writes.
isText :: Text -> Bool
isText text = not (Text.null text) && not (Text.any (== '\0') text) && Text.length text <= maximumNameLength

isAmount :: Cents -> Bool
isAmount amount = amount > Money.zero && amount <= Money.maximumAmount

-- | Refuses a deadline that is already past, and a monthly amount above what the deadline
-- asks for. A person who only changes another field of a late goal is not asked to move
-- the deadline.
checkDeadline
  :: Month
  -- ^ when the change is made
  -> Maybe Plan
  -- ^ the goal before the change
  -> Plan
  -> Either Refusal ()
checkDeadline current previous plan = case plan.deadline of
  Nothing -> Right ()
  Just deadline
    | fmap schedule previous == Just (schedule plan) -> Right ()
    | left < 0 -> Left (Invalid ["deadline"])
    | left > 0 && plan.monthly > divideUp plan.target left -> Left (Invalid ["monthly_cents"])
    | otherwise -> Right ()
   where
    left = Calendar.monthsUntil deadline current
 where
  schedule :: Plan -> (Maybe Month, Cents, Cents)
  schedule content = (content.deadline, content.monthly, content.target)

-- | Divides an amount into equal parts. It rounds up: rounding down would leave the last
-- cents behind.
divideUp :: Cents -> Int -> Cents
divideUp amount parts = Money.cents (timesNeeded amount (toInteger parts))

-- | How many times a positive number is needed to reach an amount.
timesNeeded :: Cents -> Integer -> Integer
timesNeeded amount step = (Money.toInteger amount + step - 1) `div` step

-- | A goal to record.
data NewGoal = NewGoal
  { plan :: Plan
  , createdOn :: Date
  }
  deriving stock (Eq, Show)

-- | A goal that is recorded.
data Goal = Goal
  { identifier :: UUID
  , plan :: Plan
  , createdOn :: Date
  }
  deriving stock (Eq, Show)

-- | Money that a person put in a goal.
data Contribution = Contribution
  { identifier :: UUID
  -- ^ chosen by the caller: repeating it changes nothing
  , goal :: UUID
  , amount :: Cents
  , madeOn :: Date
  }
  deriving stock (Eq, Show)

-- | How much of a contribution the goal still takes: what passes the target is left out.
accept :: Plan -> Cents -> Either Refusal Cents
accept plan amount
  | not (isAmount amount) = Left (Invalid ["amount_cents"])
  | accepted == Money.zero = Left GoalCompleted
  | otherwise = Right accepted
 where
  accepted = min amount (remainingOf plan)

remainingOf :: Plan -> Cents
remainingOf plan = Money.subtract plan.saved plan.target

-- | How a goal is going.
data Status
  = Completed
  | Overdue
  | AtRisk
  | NeedsAttention
  | InProgress
  deriving stock (Bounded, Enum, Eq, Show)

-- | A goal with everything that derives from it.
data Progress = Progress
  { goal :: Goal
  , remaining :: Cents
  , share :: BasisPoints
  , monthsLeft :: Maybe Int
  -- ^ negative after the deadline
  , projectedMonth :: Maybe Month
  -- ^ when the monthly amount completes the goal, if that takes less than 50 years
  , requiredMonthly :: Cents
  -- ^ what completes the goal in time
  , status :: Status
  }
  deriving stock (Eq, Show)

-- | Derives the progress of a goal in a month.
progressOf :: Month -> Goal -> Progress
progressOf current goal =
  Progress
    { goal
    , remaining
    , share = shareOf plan.saved plan.target
    , monthsLeft
    , projectedMonth = projectionOf current monthsLeft payments
    , requiredMonthly = case monthsLeft of
        Just left | left > 0 -> divideUp remaining left
        _ -> remaining
    , status = statusOf remaining monthsLeft payments
    }
 where
  plan = goal.plan
  remaining = remainingOf plan
  monthsLeft = (`Calendar.monthsUntil` current) <$> plan.deadline
  payments
    | plan.monthly == Money.zero = Nothing
    | otherwise = Just (timesNeeded remaining (Money.toInteger plan.monthly))

-- | How much of the target is saved. Only what is complete reaches the whole: the rounding
-- must not hide what is missing.
shareOf :: Cents -> Cents -> BasisPoints
shareOf saved target
  | saved < target = min largestUnfinished (Money.share saved target)
  | otherwise = Money.share saved target

-- | It is 99,9%, the largest share that a page with one decimal does not write as 100%.
largestUnfinished :: BasisPoints
largestUnfinished = BasisPoints 9_990

-- | When the last payment is. A payment that completes the goal in the month of its
-- deadline is the one of this month.
projectionOf
  :: Month
  -> Maybe Int
  -- ^ the months left
  -> Maybe Integer
  -- ^ how many payments are missing
  -> Maybe Month
projectionOf current monthsLeft = \case
  Just payments
    | monthsLeft == Just 0 && payments <= lastPayment -> Just current
    | payments <= longestProjection -> Just (Calendar.addMonths (fromInteger payments) current)
  _ -> Nothing

-- | It is 50 years: beyond it, a projection means nothing.
longestProjection :: Integer
longestProjection = 600

-- | The payment that the month of the deadline still takes.
lastPayment :: Integer
lastPayment = 1

-- | Compares months, not days: a goal has until the end of the month of its deadline.
statusOf
  :: Cents
  -- ^ what is missing
  -> Maybe Int
  -- ^ the months left
  -> Maybe Integer
  -- ^ how many payments are missing
  -> Status
statusOf remaining monthsLeft payments
  | remaining == Money.zero = Completed
  | otherwise = maybe InProgress untilDeadline monthsLeft
 where
  untilDeadline left
    | left < 0 = Overdue
    | maybe False (> max (toInteger left) lastPayment) payments = AtRisk
    | left <= warningMonths = NeedsAttention
    | otherwise = InProgress

-- | When a deadline starts to ask for attention.
warningMonths :: Int
warningMonths = 3

-- | The totals of many goals.
data Summary = Summary
  { count :: Int
  , completed :: Int
  , atRisk :: Int
  , target :: Cents
  , saved :: Cents
  , remaining :: Cents
  , monthly :: Cents
  -- ^ without the completed goals, which take no more money
  , leftThisMonth :: Cents
  -- ^ what the monthly amounts still ask for in the current month
  , share :: BasisPoints
  }
  deriving stock (Eq, Show)

-- | Adds up the goals.
summarize
  :: Map UUID Cents
  -- ^ what each goal already received in the current month
  -> [Progress]
  -> Summary
summarize received goals =
  Summary
    { count = length goals
    , completed = length (filter ((== Completed) . (.status)) goals)
    , atRisk = length (filter ((`elem` [AtRisk, Overdue]) . (.status)) goals)
    , target
    , saved
    , remaining = Money.total (map (.remaining) goals)
    , monthly = Money.total [progress.goal.plan.monthly | progress <- goals, progress.status /= Completed]
    , leftThisMonth = Money.total (map leftOf goals)
    , share = shareOf saved target
    }
 where
  leftOf progress = askedNow (Map.findWithDefault Money.zero progress.goal.identifier received) progress
  target = Money.total (map (.goal.plan.target) goals)
  saved = Money.total (map (.goal.plan.saved) goals)

-- | What a goal still asks for in this month: the rest of its monthly amount, and never more
-- than what is missing. A goal without a monthly amount asks for nothing.
askedNow
  :: Cents
  -- ^ what it already received in this month
  -> Progress
  -> Cents
askedNow received progress =
  min progress.remaining (max Money.zero (Money.subtract received progress.goal.plan.monthly))

instance FromJSON Kind where
  parseJSON = withText "Kind" $ maybe (fail "unknown kind of goal") pure . parseKind

instance ToJSON Kind where
  toJSON = toJSON . kindCode

instance ToJSON Status where
  toJSON = \case
    Completed -> "completed"
    Overdue -> "overdue"
    AtRisk -> "at_risk"
    NeedsAttention -> "attention"
    InProgress -> "in_progress"

instance ToJSON Goal where
  toJSON = object . goalPairs

goalPairs :: Goal -> [Pair]
goalPairs goal =
  [ "id" .= goal.identifier
  , "name" .= goal.plan.name
  , "kind" .= goal.plan.kind
  , "target_cents" .= goal.plan.target
  , "saved_cents" .= goal.plan.saved
  , "monthly_cents" .= goal.plan.monthly
  , "deadline" .= goal.plan.deadline
  , "created_on" .= goal.createdOn
  ]

instance ToJSON Contribution where
  toJSON contribution =
    object
      [ "id" .= contribution.identifier
      , "goal_id" .= contribution.goal
      , "amount_cents" .= contribution.amount
      , "date" .= contribution.madeOn
      ]

instance ToJSON Progress where
  toJSON progress =
    object $
      goalPairs progress.goal
        <> [ "remaining_cents" .= progress.remaining
           , "progress_bp" .= progress.share
           , "months_left" .= progress.monthsLeft
           , "projected_month" .= progress.projectedMonth
           , "required_monthly_cents" .= progress.requiredMonthly
           , "status" .= progress.status
           ]

instance ToJSON Summary where
  toJSON summary =
    object
      [ "count" .= summary.count
      , "completed" .= summary.completed
      , "at_risk" .= summary.atRisk
      , "target_cents" .= summary.target
      , "saved_cents" .= summary.saved
      , "remaining_cents" .= summary.remaining
      , "monthly_cents" .= summary.monthly
      , "left_this_month_cents" .= summary.leftThisMonth
      , "progress_bp" .= summary.share
      ]
