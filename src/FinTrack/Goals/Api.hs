-- | The routes of the service and what answers each one.
module FinTrack.Goals.Api
  ( Api
  , Dependencies (..)
  , api
  )
where

import Control.Monad.IO.Class (liftIO)
import Data.Aeson (Value, object, (.=))
import Data.Maybe (mapMaybe)
import Data.UUID.Types (UUID)
import Data.UUID.Types qualified as Uuid
import FinTrack.Calendar (Date, Month)
import FinTrack.Calendar qualified as Calendar
import FinTrack.Category (Category)
import FinTrack.Goals.Backup (Backup)
import FinTrack.Goals.Backup qualified as Backup
import FinTrack.Goals.Budget (Budget (..), Usual)
import FinTrack.Goals.Budget qualified as Budget
import FinTrack.Goals.Goal (Contribution (..), Draft, Goal, NewGoal (..), Plan)
import FinTrack.Goals.Goal qualified as Goal
import FinTrack.Goals.Ledger (Ledger (..))
import FinTrack.Goals.Refusal (Refusal (..))
import FinTrack.Goals.Request
import FinTrack.Goals.Spreadsheet qualified as Spreadsheet
import FinTrack.Goals.Spreadsheet.Reading qualified as Spreadsheet
import FinTrack.Goals.Store qualified as Store
import FinTrack.Money (Cents)
import FinTrack.Money qualified as Money
import FinTrack.Service.Database (Database, Keeping (..))
import FinTrack.Service.Database qualified as Database
import FinTrack.Service.Http (Health, health)
import FinTrack.Service.Http.Action (Action)
import FinTrack.Service.Http.Action qualified as Action
import FinTrack.Service.Http.Combinators
import FinTrack.Service.Http.File (File (..), Purpose (..), SendFile, excel)
import FinTrack.Service.Problem (Failure, Problem (..))
import FinTrack.Service.Problem qualified as Problem
import GHC.Generics (Generic)
import Servant.API
import Servant.Server (ServerT)
import Servant.Server.Generic (AsServerT)

-- | Everything that the service answers.
type Api =
  Health
    :<|> Owned
      :> ( NamedRoutes GoalRoutes
             :<|> NamedRoutes BudgetRoutes
             :<|> NamedRoutes BackupRoutes
         )

data GoalRoutes mode = GoalRoutes
  { list :: mode :- "goals" :> Get '[JSON] Value
  , create :: mode :- "goals" :> RequestKey :> JsonBody 1 GoalContent :> PostCreated '[JSON] Goal
  , update :: mode :- "goals" :> Id :> JsonBody 1 GoalChange :> PutNoContent
  , delete :: mode :- "goals" :> Id :> DeleteNoContent
  , contributions :: mode :- "goals" :> Id :> "contributions" :> Get '[JSON] [Contribution]
  , contribute
      :: mode
        :- "goals" :> Id :> "contributions" :> ContributionId :> JsonBody 1 ContributionAmount :> PutNoContent
  , deleteContribution :: mode :- "goals" :> Id :> "contributions" :> ContributionId :> DeleteNoContent
  , export :: mode :- "goals" :> "file" :> SendFile
  , bring :: mode :- "goals" :> "file" :> FileBody 32 :> PostNoContent
  }
  deriving stock (Generic)

type ContributionId = Capture "contribution" UUID

data BudgetRoutes mode = BudgetRoutes
  { month :: mode :- "budgets" :> Capture "month" Month :> Get '[JSON] Value
  , usual :: mode :- "budgets" :> Capture "month" Month :> "usual" :> Get '[JSON] Usual
  , set
      :: mode
        :- "budgets"
          :> Capture "month" Month
          :> Capture "category" Category
          :> JsonBody 1 BudgetLimit
          :> PutNoContent
  , copy :: mode :- "budgets" :> Capture "month" Month :> "copy" :> PostNoContent
  }
  deriving stock (Generic)

data BackupRoutes mode = BackupRoutes
  { take :: mode :- "backup" :> Get '[JSON] Backup
  , restore :: mode :- "backup" :> QueryParam "dry_run" Bool :> JsonBody 64 Backup.Draft :> PutNoContent
  }
  deriving stock (Generic)

-- | What the routes need.
data Dependencies = Dependencies
  { database :: Database
  , ledger :: Ledger
  , today :: IO Date
  -- ^ the day where the owners live
  }

-- | Answers every route.
api :: Dependencies -> ServerT Api Action
api dependencies =
  health (Just (Database.answers dependencies.database))
    :<|> \owner ->
      goalRoutes dependencies owner
        :<|> budgetRoutes dependencies owner
        :<|> backupRoutes dependencies owner

goalRoutes :: Dependencies -> Owner -> GoalRoutes (AsServerT Action)
goalRoutes dependencies owner =
  GoalRoutes
    { list = do
        current <- currentMonth dependencies
        goals <- map (Goal.progressOf current) <$> liftIO (Store.goals database owner)
        received <- liftIO (Store.receivedIn database owner current)
        pure (object ["goals" .= goals, "summary" .= Goal.summarize received goals])
    , create = \request (GoalContent draft) -> do
        plan <- checked draft
        createdOn <- liftIO dependencies.today
        accepted (Store.create database owner request NewGoal{plan, createdOn})
    , update = \goal change -> do
        plan <- checked change.content
        current <- currentMonth dependencies
        done (Store.update database owner goal change.seenSaved plan current)
    , delete = done . Store.delete database owner
    , contributions = accepted . Store.contributions database owner
    , contribute = \goal identifier (ContributionAmount amount) -> do
        madeOn <- liftIO dependencies.today
        contributeOnce database owner Contribution{identifier, goal, amount, madeOn}
    , deleteContribution = \goal identifier -> done (Store.deleteContribution database owner goal identifier)
    , export = do
        goals <- liftIO (Store.goals database owner)
        budgets <- liftIO (Store.allBudgets database owner)
        pure
          File
            { name = "metas.xlsx"
            , mediaType = excel
            , purpose = Download
            , content = Spreadsheet.write goals budgets
            }
    , bring = \file -> do
        categories <- dependencies.ledger.categories owner
        today <- liftIO dependencies.today
        content <- Spreadsheet.readFrom categories today file `Action.orRefuse` Problem.invalidLines
        done (Store.importAll database owner content.goals content.budgets)
    }
 where
  database = dependencies.database

checked :: Draft -> Action Plan
checked draft = Goal.check draft `Action.orRefuse` Problem.invalidFields

-- | The caller chooses the identifier: sending it again after a lost answer never counts
-- twice. An empty one names nothing, and a backup with it could not be restored.
contributeOnce :: Database -> Owner -> Contribution -> Action NoContent
contributeOnce database owner contribution
  | Uuid.null contribution.identifier = Action.refuse Problem.notFound
  | otherwise = done (Store.contribute database owner contribution)

budgetRoutes :: Dependencies -> Owner -> BudgetRoutes (AsServerT Action)
budgetRoutes dependencies owner =
  BudgetRoutes
    { month = \month -> do
        ((budgets, categories), spending) <-
          liftIO (Store.budgetsOf database owner month)
            `Action.concurrently` ledger.categories owner
            `Action.concurrently` ledger.spending owner month
        pure $
          object
            [ "month" .= month
            , "budgets" .= Budget.usages budgets categories spending
            , "summary" .= Budget.summarize budgets spending
            ]
    , usual = \month -> Budget.usual <$> Action.forConcurrently (monthsBefore month) (ledger.spending owner)
    , set = \month category (BudgetLimit limit) -> do
        checkBudget ledger owner category limit
        done (Store.setBudget database owner Budget{month, category, limit})
    , copy = \month -> do
        categories <- ledger.categories owner
        done (Store.copyBudgets database owner month (Budget.inUse categories))
    }
 where
  database = dependencies.database
  ledger = dependencies.ledger

-- | The months that tell what is usual, without the ones before the first year that the
-- calendar accepts.
monthsBefore :: Month -> [Month]
monthsBefore month = mapMaybe (valid . (`Calendar.addMonths` month) . negate) [1 .. Budget.usualMonths]
 where
  valid before = Calendar.makeMonth (Calendar.yearOf before) (Calendar.monthOfYear before)

-- | A person may always remove the budget of a category that is gone.
checkBudget :: Ledger -> Owner -> Category -> Cents -> Action ()
checkBudget ledger owner category limit
  | limit == Money.zero = pure ()
  | not (Budget.isLimit limit) = Action.refuseWith (Problem.invalidFields ["limit_cents"])
  | otherwise = do
      categories <- ledger.categories owner
      Budget.checkCategory category categories `Action.orRefuse` explain

backupRoutes :: Dependencies -> Owner -> BackupRoutes (AsServerT Action)
backupRoutes dependencies owner =
  BackupRoutes
    { take = liftIO (Store.backup database owner)
    , restore = \dryRun draft -> do
        backup <- Backup.check draft `Action.orRefuse` Problem.invalidFields
        done (Store.restore (if dryRun == Just True then OnlyTry else Keep) database owner backup)
    }
 where
  database = dependencies.database

currentMonth :: Dependencies -> Action Month
currentMonth dependencies = Calendar.monthOf <$> liftIO dependencies.today

-- | Runs a change whose answer has a body.
accepted :: IO (Either Refusal a) -> Action a
accepted change = liftIO change >>= (`Action.orRefuse` explain)

-- | Runs a change whose answer has none.
done :: IO (Either Refusal ()) -> Action NoContent
done change = NoContent <$ accepted change

-- | Tells the caller why a change was refused.
explain :: Refusal -> Failure
explain = \case
  NotFound -> Problem.failure Problem.notFound
  Invalid fields -> Problem.invalidFields fields
  GoalCompleted -> conflict "goal_completed" "The goal has nothing left to save"
  GoalChanged -> conflict "goal_changed" "The saved amount changed since the goal was read"
  AlreadySent -> conflict "already_sent" "The same request was recorded with other values"
  NothingToCopy -> conflict "nothing_to_copy" "No earlier month has a limit that this one lacks"
 where
  conflict code title = Problem.failure Problem{status = 409, code, title}
