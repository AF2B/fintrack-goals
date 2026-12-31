-- | Checks the rules of the plans, the files and the whole service.
module Main (main) where

import FinTrack.Goals.BudgetTest qualified
import FinTrack.Goals.GoalTest qualified
import FinTrack.Goals.ServiceTest qualified
import FinTrack.Goals.SpreadsheetTest qualified
import FinTrack.Goals.Store (migrations)
import FinTrack.Service.Testing (withTestDatabase)
import Test.Tasty (defaultMain, testGroup)

main :: IO ()
main = withTestDatabase migrations FinTrack.Goals.ServiceTest.tests $ \service ->
  defaultMain $
    testGroup
      "fintrack-goals"
      [ FinTrack.Goals.GoalTest.tests
      , FinTrack.Goals.BudgetTest.tests
      , FinTrack.Goals.SpreadsheetTest.tests
      , service
      ]
