-- | Everything that the service keeps about an owner. Restoring a backup brings back
-- exactly the state that it was taken from.
module FinTrack.Goals.Backup
  ( Backup (..)
  , Draft
  , check
  )
where

import Control.Monad (void)
import Data.Aeson (FromJSON (..), ToJSON (..), object, (.=))
import Data.Either (lefts)
import Data.Maybe (catMaybes)
import Data.Set (Set)
import Data.Set qualified as Set
import Data.Text (Text)
import Data.Text qualified as Text
import Data.UUID.Types (UUID)
import Data.UUID.Types qualified as Uuid
import FinTrack.Calendar (Date, Month)
import FinTrack.Category (Category)
import FinTrack.Goals.Budget (Budget (..), isLimit)
import FinTrack.Goals.Goal (Contribution (..), Goal (..))
import FinTrack.Goals.Goal qualified as Goal
import FinTrack.Goals.Request (goalFields)
import FinTrack.Money (Cents)
import FinTrack.Money qualified as Money
import FinTrack.Service.Fields qualified as Fields

-- | A backup whose every item is valid.
data Backup = Backup
  { goals :: [Goal]
  , contributions :: [Contribution]
  , budgets :: [Budget]
  }
  deriving stock (Eq, Show)

-- | A backup as it came, before any check.
data Draft = Draft
  { goals :: [GoalDraft]
  , contributions :: [ContributionDraft]
  , budgets :: [BudgetDraft]
  }

data GoalDraft = GoalDraft
  { identifier :: Maybe UUID
  , content :: Goal.Draft
  , createdOn :: Maybe Date
  }

data ContributionDraft = ContributionDraft
  { identifier :: Maybe UUID
  , goal :: Maybe UUID
  , amount :: Cents
  , madeOn :: Maybe Date
  }

data BudgetDraft = BudgetDraft
  { month :: Maybe Month
  , category :: Maybe Category
  , limit :: Cents
  }

-- | Checks every item.
check
  :: Draft
  -> Either [Text] Backup
  -- ^ the place of each invalid item, such as @goals[3]@, or the backup
check draft = case (goals, contributions, budgets) of
  (Right validGoals, Right validContributions, Right validBudgets) ->
    Right Backup{goals = validGoals, contributions = validContributions, budgets = validBudgets}
  _ -> Left (concat (lefts [void goals, void contributions, void budgets]))
 where
  goals = checkAll "goals" (zipWith checkGoal (idsBefore draft.goals) draft.goals)
  contributions = checkAll "contributions" (map (checkContribution known) draft.contributions)
  budgets = checkAll "budgets" (map checkBudget draft.budgets)
  known = Set.fromList [identifier | GoalDraft{identifier = Just identifier} <- draft.goals]

checkAll :: Text -> [Maybe a] -> Either [Text] [a]
checkAll list items = case [place | (place, Nothing) <- zip places items] of
  [] -> Right (catMaybes items)
  invalid -> Left invalid
 where
  places = [list <> "[" <> Text.show index <> "]" | index <- [0 :: Int ..]]

-- | The identifiers that come before each goal, to find one that repeats.
idsBefore :: [GoalDraft] -> [Set UUID]
idsBefore = scanl (\before goal -> maybe before (`Set.insert` before) goal.identifier) Set.empty

checkGoal :: Set UUID -> GoalDraft -> Maybe Goal
checkGoal before draft = case (draft.identifier, Goal.check draft.content, draft.createdOn) of
  (Just identifier, Right plan, Just createdOn)
    | identifier /= Uuid.nil && identifier `Set.notMember` before ->
        Just Goal{identifier, plan, createdOn}
  _ -> Nothing

checkContribution
  :: Set UUID
  -- ^ the goals of the backup
  -> ContributionDraft
  -> Maybe Contribution
checkContribution known draft = case draft of
  ContributionDraft{identifier = Just identifier, goal = Just goal, amount, madeOn = Just madeOn}
    | identifier /= Uuid.nil && goal `Set.member` known && isLimit amount ->
        Just Contribution{identifier, goal, amount, madeOn}
  _ -> Nothing

checkBudget :: BudgetDraft -> Maybe Budget
checkBudget draft = case draft of
  BudgetDraft{month = Just month, category = Just category, limit}
    | isLimit limit -> Just Budget{month, category, limit}
  _ -> Nothing

instance ToJSON Backup where
  toJSON backup =
    object
      ["goals" .= backup.goals, "contributions" .= backup.contributions, "budgets" .= backup.budgets]

instance FromJSON Draft where
  parseJSON =
    Fields.record "Backup" $
      Draft
        <$> Fields.withDefault "goals" []
        <*> Fields.withDefault "contributions" []
        <*> Fields.withDefault "budgets" []

instance FromJSON GoalDraft where
  parseJSON =
    Fields.record "Goal" $
      GoalDraft <$> Fields.optional "id" <*> goalFields <*> Fields.optional "created_on"

instance FromJSON ContributionDraft where
  parseJSON =
    Fields.record "Contribution" $
      ContributionDraft
        <$> Fields.optional "id"
        <*> Fields.optional "goal_id"
        <*> Fields.withDefault "amount_cents" Money.zero
        <*> Fields.optional "date"

instance FromJSON BudgetDraft where
  parseJSON =
    Fields.record "Budget" $
      BudgetDraft
        <$> Fields.optional "month"
        <*> Fields.optional "category"
        <*> Fields.withDefault "limit_cents" Money.zero
