module FinTrack.Goals.BudgetTest (tests) where

import Data.Map.Strict qualified as Map
import Data.Maybe (fromMaybe)
import Data.UUID.Types qualified as Uuid
import FinTrack.Calendar (Month)
import FinTrack.Calendar qualified as Calendar
import FinTrack.Category (Builtin (..), Category (..), Info (..), builtins)
import FinTrack.Goals.Budget
import FinTrack.Goals.Refusal (Refusal (..))
import FinTrack.Money (BasisPoints (..))
import FinTrack.Money qualified as Money
import Test.Tasty (TestTree, testGroup)
import Test.Tasty.HUnit (testCase, (@?=))

tests :: TestTree
tests =
  testGroup
    "budgets"
    [ testGroup
        "status"
        [ testCase name $
            map
              (.status)
              (usages [budget food limit | limit > 0] [known food] (Map.fromList [(food, Money.cents spent)]))
              @?= [expected]
        | (name, limit, spent, expected) <-
            [ ("without a limit", 0, 5_000, WithoutBudget)
            , ("nothing spent", 10_000, 0, WithinBudget)
            , ("at 85%", 10_000, 8_500, WithinBudget)
            , ("above 85%", 10_000, 8_501, NearLimit)
            , ("all of it", 10_000, 10_000, NearLimit)
            , ("one cent over", 10_000, 10_001, OverBudget)
            ]
        ]
    , testCase "nobody limits how much salary may come in" $
        filter
          (.category.isIncome)
          (usages [] [KnownCategory{info, isRemoved = False} | info <- builtins] mempty)
          @?= []
    , testCase "a removed category is shown only with a budget" $ do
        let removed = [(known food){isRemoved = True}, (known rent){isRemoved = True}]
        map (.category.category) (usages [budget food 1] removed mempty) @?= [food]
        checkCategory food removed @?= Left (Invalid ["category"])
        checkCategory (Builtin Other) removed @?= Left (Invalid ["category"])
        checkCategory food [known food] @?= Right ()
    , testCase "the totals add up to all that was spent" $ do
        let spending = Map.fromList [(food, Money.cents 12_000), (trips, Money.cents 500)]
        summarize [budget food 10_000, budget rent 30_000] spending
          @?= summary 40_000 12_000 28_000 3_000 500
        summarize [] spending @?= summary 0 0 0 0 12_500
        summarize [] mempty @?= summary 0 0 0 0 0
    , testCase "what is usual is the average of the months in use" $ do
        usual
          [ Map.fromList [(food, Money.cents 1_000)]
          , mempty
          , Map.fromList [(food, Money.cents 2_001), (rent, Money.cents 500)]
          ]
          @?= Usual
            { months = 2
            , categories = [UsualSpending food (Money.cents 1_500), UsualSpending rent (Money.cents 250)]
            }
        usual [] @?= Usual{months = 0, categories = []}
    ]
 where
  summary limit spent remaining used unplanned =
    Summary
      { limit = Money.cents limit
      , spent = Money.cents spent
      , remaining = Money.cents remaining
      , used = BasisPoints used
      , unplanned = Money.cents unplanned
      }
  known category =
    KnownCategory
      { info = Info{category, label = "Categoria", icon = "", isIncome = False}
      , isRemoved = False
      }
  budget category limit = Budget{month, category, limit = Money.cents limit}

food, rent, trips :: Category
food = Custom (Uuid.fromWords64 1 1)
rent = Custom (Uuid.fromWords64 1 2)
trips = Custom (Uuid.fromWords64 1 3)

month :: Month
month = fromMaybe (error "the month of the tests") (Calendar.parseMonth "2026-04")
