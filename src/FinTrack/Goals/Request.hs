-- | The bodies that the service accepts.
module FinTrack.Goals.Request
  ( GoalContent (..)
  , GoalChange (..)
  , ContributionAmount (..)
  , BudgetLimit (..)
  , goalFields
  )
where

import Data.Aeson (FromJSON (..))
import FinTrack.Goals.Goal (Draft (..))
import FinTrack.Money (Cents)
import FinTrack.Money qualified as Money
import FinTrack.Service.Fields (Fields)
import FinTrack.Service.Fields qualified as Fields

-- | What a person writes about a new goal.
newtype GoalContent = GoalContent Draft

-- | The new content of a goal that exists.
data GoalChange = GoalChange
  { content :: Draft
  , seenSaved :: Maybe Cents
  -- ^ the saved amount when the person started to edit. Without it, the new amount
  -- replaces whatever is recorded.
  }

-- | How much a person puts in a goal.
newtype ContributionAmount = ContributionAmount Cents

-- | The limit of a budget. Zero removes it.
newtype BudgetLimit = BudgetLimit Cents

-- | The fields of a goal. What is absent stays empty, and the rules of a goal report it.
goalFields :: Fields Draft
goalFields =
  Draft
    <$> Fields.withDefault "name" ""
    <*> Fields.optional "kind"
    <*> Fields.withDefault "target_cents" Money.zero
    <*> Fields.withDefault "saved_cents" Money.zero
    <*> Fields.withDefault "monthly_cents" Money.zero
    <*> Fields.optional "deadline"

instance FromJSON GoalContent where
  parseJSON = Fields.record "Goal" (GoalContent <$> goalFields)

instance FromJSON GoalChange where
  parseJSON = Fields.record "Goal" (GoalChange <$> goalFields <*> Fields.optional "seen_saved_cents")

instance FromJSON ContributionAmount where
  parseJSON =
    Fields.record "Contribution" (ContributionAmount <$> Fields.withDefault "amount_cents" Money.zero)

instance FromJSON BudgetLimit where
  parseJSON = Fields.record "Budget" (BudgetLimit <$> Fields.withDefault "limit_cents" Money.zero)
