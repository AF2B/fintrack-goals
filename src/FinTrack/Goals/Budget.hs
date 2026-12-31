-- | Budgets: how much a person intends to spend in each category during a month.
module FinTrack.Goals.Budget
  ( Budget (..)
  , isLimit

    -- * What the ledger knows
  , KnownCategory (..)
  , checkCategory
  , inUse
  , Spending

    -- * What a person sees
  , Status (..)
  , Usage (..)
  , usages
  , Summary (..)
  , summarize

    -- * What is usual
  , Usual (..)
  , UsualSpending (..)
  , usualMonths
  , usual
  )
where

import Data.Aeson (FromJSON (..), ToJSON (..), object, withObject, (.!=), (.:?), (.=))
import Data.List (sortOn)
import Data.Map.Strict (Map)
import Data.Map.Strict qualified as Map
import Data.Maybe (isJust)
import FinTrack.Calendar (Month)
import FinTrack.Category (Category, Info)
import FinTrack.Category qualified as Category
import FinTrack.Goals.Refusal (Refusal (..))
import FinTrack.Money (BasisPoints (..), Cents)
import FinTrack.Money qualified as Money

-- | The limit of a category in a month.
data Budget = Budget
  { month :: Month
  , category :: Category
  , limit :: Cents
  }
  deriving stock (Eq, Show)

-- | Whether an amount may be the limit of a budget.
isLimit :: Cents -> Bool
isLimit limit = limit > Money.zero && limit <= Money.maximumAmount

-- | A category of the owner.
data KnownCategory = KnownCategory
  { info :: Info
  , isRemoved :: Bool
  }
  deriving stock (Eq, Show)

-- | Refuses a category that the owner does not have, or removed.
checkCategory :: Category -> [KnownCategory] -> Either Refusal ()
checkCategory category known
  | category `elem` inUse known = Right ()
  | otherwise = Left (Invalid ["category"])

-- | The categories that a new budget may have.
inUse :: [KnownCategory] -> [Category]
inUse known = [one.info.category | one <- known, not one.isRemoved]

-- | How much went to each category in a month.
type Spending = Map Category Cents

-- | How a budget is going.
data Status
  = WithoutBudget
  | WithinBudget
  | NearLimit
  | OverBudget
  deriving stock (Eq, Show)

-- | A category with its budget and what was spent.
data Usage = Usage
  { category :: Info
  , limit :: Cents
  -- ^ zero without a budget
  , spent :: Cents
  , remaining :: Cents
  -- ^ negative when more than the limit was spent
  , used :: BasisPoints
  , status :: Status
  }
  deriving stock (Eq, Show)

-- | Compares the budgets of a month with what was spent. A category that was removed, or
-- that is only for income, is shown only while it has a budget.
usages
  :: [Budget]
  -> [KnownCategory]
  -- ^ the categories of the owner, in the order to show
  -> Spending
  -> [Usage]
usages budgets known spending =
  [ usageOf one.info limit (spentIn one.info.category spending)
  | one <- known
  , let limit = Map.lookup one.info.category limits
  , isJust limit || not (one.isRemoved || one.info.isIncome)
  ]
 where
  limits = Map.fromList [(budget.category, budget.limit) | budget <- budgets]

usageOf :: Info -> Maybe Cents -> Cents -> Usage
usageOf category budget spent = case budget of
  Nothing ->
    Usage
      { category
      , limit = Money.zero
      , spent
      , remaining = Money.zero
      , used = BasisPoints 0
      , status = WithoutBudget
      }
  Just limit ->
    Usage{category, limit, spent, remaining = Money.subtract spent limit, used, status}
   where
    used = Money.share spent limit
    status
      | spent > limit = OverBudget
      | used > warningShare = NearLimit
      | otherwise = WithinBudget

-- | How much of a budget may go before it asks for attention: 85%.
warningShare :: BasisPoints
warningShare = BasisPoints 8_500

spentIn :: Category -> Spending -> Cents
spentIn = Map.findWithDefault Money.zero

-- | The budgets of a month, added up.
data Summary = Summary
  { limit :: Cents
  , spent :: Cents
  -- ^ only in the categories with a budget
  , remaining :: Cents
  , used :: BasisPoints
  , unplanned :: Cents
  -- ^ what went to the other categories: with 'spent', it is all that was spent
  }
  deriving stock (Eq, Show)

-- | Adds up the budgets of a month.
summarize :: [Budget] -> Spending -> Summary
summarize budgets spending =
  Summary
    { limit
    , spent
    , remaining = Money.subtract spent limit
    , used = Money.share spent limit
    , unplanned = Money.subtract spent (Money.total spending)
    }
 where
  limit = Money.total (map (.limit) budgets)
  spent = Money.total [spentIn budget.category spending | budget <- budgets]

-- | What a person spends in a common month.
data Usual = Usual
  { months :: Int
  -- ^ how many months the averages come from
  , categories :: [UsualSpending]
  }
  deriving stock (Eq, Show)

-- | The average of a category.
data UsualSpending = UsualSpending
  { category :: Category
  , average :: Cents
  }
  deriving stock (Eq, Show)

-- | How many months tell what is usual: enough to soften an odd one, and few enough to
-- follow a change of habits.
usualMonths :: Int
usualMonths = 3

-- | Averages the spending of some months. A month without any spending is from before the
-- person used the ledger, and does not count. Cents that do not divide are left out.
usual :: [Spending] -> Usual
usual spendings =
  Usual
    { months = length known
    , categories = sortOn (Category.code . (.category)) (map average (Map.toList totals))
    }
 where
  known = filter (not . Map.null) spendings
  totals = Map.unionsWith (<>) known
  average (category, total) =
    UsualSpending
      { category
      , average = Money.cents (Money.toInteger total `quot` toInteger (length known))
      }

instance ToJSON Budget where
  toJSON budget =
    object ["month" .= budget.month, "category" .= budget.category, "limit_cents" .= budget.limit]

instance FromJSON KnownCategory where
  parseJSON value =
    KnownCategory
      <$> parseJSON value
      <*> withObject "KnownCategory" (\fields -> fields .:? "removed" .!= False) value

instance ToJSON Status where
  toJSON = \case
    WithoutBudget -> "none"
    WithinBudget -> "ok"
    NearLimit -> "warning"
    OverBudget -> "over"

instance ToJSON Usage where
  toJSON usage =
    object
      [ "category" .= usage.category
      , "limit_cents" .= usage.limit
      , "spent_cents" .= usage.spent
      , "remaining_cents" .= usage.remaining
      , "used_bp" .= usage.used
      , "status" .= usage.status
      ]

instance ToJSON Summary where
  toJSON summary =
    object
      [ "limit_cents" .= summary.limit
      , "spent_cents" .= summary.spent
      , "remaining_cents" .= summary.remaining
      , "used_bp" .= summary.used
      , "unplanned_cents" .= summary.unplanned
      ]

instance ToJSON Usual where
  toJSON common = object ["months" .= common.months, "categories" .= common.categories]

instance ToJSON UsualSpending where
  toJSON spending = object ["category" .= spending.category, "average_cents" .= spending.average]
