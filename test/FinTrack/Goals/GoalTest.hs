module FinTrack.Goals.GoalTest (tests) where

import Data.Foldable (for_)
import Data.Map.Strict qualified as Map
import Data.Maybe (fromMaybe)
import Data.Text (Text)
import Data.UUID.Types qualified as Uuid
import FinTrack.Calendar (Date, Month)
import FinTrack.Calendar qualified as Calendar
import FinTrack.Goals.Goal
import FinTrack.Goals.Refusal (Refusal (..))
import FinTrack.Money (BasisPoints (..), Cents)
import FinTrack.Money qualified as Money
import Hedgehog (Property, assert, forAll, property, (===))
import Hedgehog.Gen qualified as Gen
import Hedgehog.Range qualified as Range
import Test.Tasty (TestTree, testGroup)
import Test.Tasty.HUnit (testCase, (@?=))
import Test.Tasty.Hedgehog (testProperty)

tests :: TestTree
tests =
  testGroup
    "goals"
    [ testCase "every kind reads back" $ do
        for_ [minBound ..] $ \kind -> parseKind (kindCode kind) @?= Just kind
        parseKind "x" @?= Nothing
    , testGroup
        "status"
        [ testCase name (statusOf (plan 100_000 saved monthly deadline) @?= expected)
        | (name, saved, monthly, deadline, expected) <-
            [ ("completed", 100_000, 0, Just "2026-01", Completed)
            , ("without deadline", 0, 100, Nothing, InProgress)
            , ("after the month of the deadline", 0, 100_000, Just "2026-03", Overdue)
            , ("in the month of the deadline", 0, 0, Just "2026-04", NeedsAttention)
            , ("in the month of the deadline, with enough", 0, 100_000, Just "2026-04", NeedsAttention)
            , ("in the month of the deadline, one cent short", 0, 99_999, Just "2026-04", AtRisk)
            , ("in the month before, with enough", 0, 100_000, Just "2026-05", NeedsAttention)
            , ("too slow", 0, 1_000, Just "2026-12", AtRisk)
            , ("close and in time", 0, 50_000, Just "2026-06", NeedsAttention)
            , ("far and in time", 0, 50_000, Just "2026-12", InProgress)
            ]
        ]
    , testCase "a projection and its totals" $ do
        let progress = progressIn (plan 100_000 25_000 20_000 (Just "2026-07"))
        progress.remaining @?= Money.cents 75_000
        progress.share @?= BasisPoints 2_500
        progress.monthsLeft @?= Just 3
        progress.projectedMonth @?= Just (month "2026-08")
        progress.requiredMonthly @?= Money.cents 25_000
        summarize mempty [progress]
          @?= Summary
            { count = 1
            , completed = 0
            , atRisk = 1
            , target = Money.cents 100_000
            , saved = Money.cents 25_000
            , remaining = Money.cents 75_000
            , monthly = Money.cents 20_000
            , leftThisMonth = Money.cents 20_000
            , share = BasisPoints 2_500
            }
    , testCase "the month of the deadline takes its own payment" $
        for_ [(100_000, "2026-04"), (150_000, "2026-04"), (99_999, "2026-06")] $ \(monthly, expected) ->
          (progressIn (plan 100_000 0 monthly (Just "2026-04"))).projectedMonth @?= Just (month expected)
    , testCase "only what is complete reaches the whole" $
        for_ [(1_000_000, 10_000), (999_960, 9_990), (999_600, 9_990), (998_000, 9_980), (0, 0)] $ \(saved, expected) -> do
          let progress = progressIn (plan 1_000_000 saved 0 Nothing)
          progress.share @?= BasisPoints expected
          (summarize mempty [progress]).share @?= BasisPoints expected
    , testCase "a projection beyond reason is absent" $ do
        let progress = progressIn (plan (Money.toInteger Money.maximumAmount) 0 1 (Just "2026-07"))
        progress.projectedMonth @?= Nothing
        progress.status @?= AtRisk
    , testCase "a completed goal asks for no more money" $ do
        let summary = summarize mempty (map progressIn [plan 1_000 1_000 300 Nothing, plan 1_000 400 50 Nothing])
        summary.monthly @?= Money.cents 50
        summary.remaining @?= Money.cents 600
        summary.completed @?= 1
        summary.leftThisMonth @?= Money.cents 50
    , testCase "a month asks only for what it did not receive"
        $ for_
          [ (0, 0, 300, 300)
          , (200, 200, 300, 100)
          , (500, 500, 300, 0)
          , (900, 200, 300, 100)
          , (950, 100, 300, 50)
          , (0, 0, 0, 0)
          ]
        $ \(saved, received, monthly, expected) -> do
          let inThisMonth = Map.singleton Uuid.nil (Money.cents received)
              summary = summarize inThisMonth [progressIn (plan 1_000 saved monthly Nothing)]
          (saved, summary.leftThisMonth) @?= (saved, Money.cents expected)
    , testCase "every invalid field is told" $
        check
          Draft
            { name = " "
            , kind = Nothing
            , target = Money.zero
            , saved = Money.cents (-1)
            , monthly = Money.cents (-1)
            , deadline = Nothing
            }
          @?= Left ["name", "kind", "target_cents", "saved_cents", "monthly_cents"]
    , testCase "a deadline must be possible" deadlines
    , testProperty "a contribution never passes the target" contributionsFit
    , testProperty "the required amount is the least that completes the goal" requiredIsEnough
    ]

deadlines :: IO ()
deadlines = do
  checkDeadline current Nothing late @?= Left (Invalid ["deadline"])
  checkDeadline current (Just late) (plan 100_000 5 1_000 (Just "2026-01")) @?= Right ()
  checkDeadline current (Just late) (plan 100_000 0 1_000 Nothing) @?= Right ()
  checkDeadline current (Just (plan 100_000 0 1_000 Nothing)) late @?= Left (Invalid ["deadline"])
  checkDeadline current Nothing (plan 100_000 0 33_334 (Just "2026-07")) @?= Right ()
  checkDeadline current Nothing (plan 100_000 0 33_335 (Just "2026-07"))
    @?= Left (Invalid ["monthly_cents"])
 where
  late = plan 100_000 0 1_000 (Just "2026-01")

contributionsFit :: Property
contributionsFit = property $ do
  target <- forAll (Gen.integral (Range.linear 1 1_000_000))
  saved <- forAll (Gen.integral (Range.linear 0 target))
  amount <- forAll (Gen.integral (Range.linear 0 1_000_000))
  accept (plan target saved 0 Nothing) (Money.cents amount) === expected target saved amount
 where
  expected target saved amount
    | amount == 0 = Left (Invalid ["amount_cents"])
    | saved == target = Left GoalCompleted
    | otherwise = Right (Money.cents (min amount (target - saved)))

requiredIsEnough :: Property
requiredIsEnough = property $ do
  target <- forAll (Gen.integral (Range.linear 1 1_000_000))
  months <- forAll (Gen.int (Range.linear 1 240))
  let deadline = Calendar.renderMonth (Calendar.addMonths months current)
      required = Money.toInteger (progressIn (plan target 0 0 (Just deadline))).requiredMonthly
  assert (required * toInteger months >= target)
  assert ((required - 1) * toInteger months < target)

statusOf :: Plan -> Status
statusOf = (.status) . progressIn

progressIn :: Plan -> Progress
progressIn content = progressOf current Goal{identifier = Uuid.nil, plan = content, createdOn = today}

plan
  :: Integer
  -- ^ the target
  -> Integer
  -- ^ the saved amount
  -> Integer
  -- ^ the monthly amount
  -> Maybe Text
  -- ^ the deadline
  -> Plan
plan target saved monthly deadline =
  Plan
    { name = "Viagem"
    , kind = Purchase
    , target = cents target
    , saved = cents saved
    , monthly = cents monthly
    , deadline = month <$> deadline
    }
 where
  cents = Money.cents :: Integer -> Cents

current :: Month
current = Calendar.monthOf today

today :: Date
today = fromMaybe (error "the day of the tests") (Calendar.parseDate "2026-04-15")

month :: Text -> Month
month = fromMaybe (error "a month of the tests") . Calendar.parseMonth
