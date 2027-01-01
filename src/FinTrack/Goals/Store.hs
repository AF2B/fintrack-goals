{-# LANGUAGE TemplateHaskell #-}

-- | Keeps the plans in PostgreSQL. Every query starts with the owner: none can reach the
-- data of someone else.
module FinTrack.Goals.Store
  ( migrations

    -- * Goals
  , goals
  , create
  , update
  , delete

    -- * Contributions
  , contributions
  , receivedIn
  , contribute
  , deleteContribution

    -- * Budgets
  , budgetsOf
  , allBudgets
  , setBudget
  , copyBudgets

    -- * Everything at once
  , importAll
  , backup
  , restore
  )
where

import Control.Monad (foldM_, unless, void, when)
import Control.Monad.Except (liftEither)
import Data.FileEmbed (embedDir)
import Data.Foldable (for_)
import Data.Map.Strict (Map)
import Data.Map.Strict qualified as Map
import Data.Maybe (isJust)
import Data.Text (Text)
import Data.UUID.Types (UUID)
import FinTrack.Calendar (Month)
import FinTrack.Calendar qualified as Calendar
import FinTrack.Category (Category)
import FinTrack.Goals.Backup (Backup (..))
import FinTrack.Goals.Budget (Budget (..))
import FinTrack.Goals.Goal (Contribution (..), Goal (..), NewGoal (..), Plan (..))
import FinTrack.Goals.Goal qualified as Goal
import FinTrack.Goals.Refusal (Refusal (..))
import FinTrack.Money (Cents)
import FinTrack.Money qualified as Money
import FinTrack.Service.Database (Database, Keeping, Parameters, Query, Row, Write)
import FinTrack.Service.Database qualified as Database
import FinTrack.Service.Http.Combinators (Owner)
import FinTrack.Service.Migration (Migration)
import FinTrack.Service.Migration qualified as Migration

-- | The steps that build the tables.
migrations :: [Migration]
migrations = Migration.fromFiles $(embedDir "migrations")

-- | Every goal of the owner, the oldest first.
goals :: Database -> Owner -> IO [Goal]
goals database = Database.run database . selectGoals

-- | Records a goal that starts today. A repeated request gives what the first one
-- recorded.
create
  :: Database
  -> Owner
  -> Maybe UUID
  -- ^ names the request, when the caller can repeat it
  -> NewGoal
  -> IO (Either Refusal Goal)
create database owner request new = Database.writeFor database owner $ do
  recorded <- maybe (pure Nothing) (Database.query . selectRequested owner) request
  case recorded of
    Just goal -> goal <$ when (goal.plan /= new.plan) (Database.refuse AlreadySent)
    Nothing -> do
      liftEither (Goal.checkDeadline (Calendar.monthOf new.createdOn) Nothing new.plan)
      identifier <- Database.query (insertGoal owner request new)
      pure Goal{identifier, plan = new.plan, createdOn = new.createdOn}

-- | Replaces the content of a goal.
update
  :: Database
  -> Owner
  -> UUID
  -> Maybe Cents
  -- ^ the saved amount that the person saw. When it is another one now, the change would
  -- undo a contribution, and is refused.
  -> Plan
  -> Month
  -- ^ when the change is made
  -> IO (Either Refusal ())
update database owner identifier seenSaved plan current = Database.writeFor database owner $ do
  goal <- findGoal owner identifier
  when (maybe False (/= goal.plan.saved) seenSaved) (Database.refuse GoalChanged)
  liftEither (Goal.checkDeadline current (Just goal.plan) plan)
  replacePlan owner identifier plan

-- | Removes a goal with its contributions.
delete :: Database -> Owner -> UUID -> IO (Either Refusal ())
delete database owner identifier =
  Database.writeFor database owner . changesOne $
    Database.execute
      "DELETE FROM goals WHERE owner_id = $1 AND id = $2"
      (Database.value owner <> Database.value identifier)

-- | The money put in a goal, the latest first.
contributions :: Database -> Owner -> UUID -> IO (Either Refusal [Contribution])
contributions database owner identifier = Database.run database $ do
  goal <- selectGoal owner identifier
  case goal of
    Nothing -> pure (Left NotFound)
    Just _ ->
      Right
        <$> Database.rows
          "SELECT id, goal_id, amount_cents, made_on FROM contributions\n\
          \WHERE owner_id = $1 AND goal_id = $2 ORDER BY made_on DESC, id"
          (Database.value owner <> Database.value identifier)
          contributionRow

-- | What each goal received in a month. The goals that received nothing are left out.
receivedIn :: Database -> Owner -> Month -> IO (Map UUID Cents)
receivedIn database owner month =
  Map.fromList
    <$> Database.run
      database
      ( Database.rows
          "SELECT goal_id, sum(amount_cents)::bigint FROM contributions\n\
          \WHERE owner_id = $1 AND made_on BETWEEN $2 AND $3 GROUP BY goal_id"
          ( Database.value owner
              <> Database.value (Calendar.dayIn month 1)
              <> Database.value (Calendar.dayIn month 31)
          )
          ((,) <$> Database.column <*> Database.column)
      )

-- | Adds to a goal what it still takes of the amount. Repeating it changes nothing.
contribute :: Database -> Owner -> Contribution -> IO (Either Refusal ())
contribute database owner contribution = Database.writeFor database owner $ do
  goal <- findGoal owner contribution.goal
  isRepeated <- Database.query (isRecorded owner contribution)
  unless isRepeated $ do
    accepted <- liftEither (Goal.accept goal.plan contribution.amount)
    _ <- Database.query (insertContributions owner [contribution{amount = accepted}])
    changesOne $
      Database.execute
        "UPDATE goals SET saved_cents = saved_cents + $3 WHERE owner_id = $1 AND id = $2"
        (Database.value owner <> Database.value goal.identifier <> Database.value accepted)

-- | Removes a contribution, and its money from the goal. It stops at zero: the person may
-- have lowered the saved amount by hand.
deleteContribution
  :: Database
  -> Owner
  -> UUID
  -- ^ the goal
  -> UUID
  -- ^ the contribution
  -> IO (Either Refusal ())
deleteContribution database owner goal identifier = Database.writeFor database owner $ do
  amount <-
    Database.query $
      Database.firstRow
        "DELETE FROM contributions WHERE owner_id = $1 AND goal_id = $2 AND id = $3 RETURNING amount_cents"
        (Database.value owner <> Database.value goal <> Database.value identifier)
        Database.column
  takenBack <- maybe (Database.refuse NotFound) pure amount
  changesOne $
    Database.execute
      "UPDATE goals SET saved_cents = greatest(saved_cents - $3, 0) WHERE owner_id = $1 AND id = $2"
      (Database.value owner <> Database.value goal <> Database.value (takenBack :: Cents))

-- | The budgets of a month.
budgetsOf :: Database -> Owner -> Month -> IO [Budget]
budgetsOf database owner month =
  Database.run database $
    Database.rows
      "SELECT month, category, limit_cents FROM budgets WHERE owner_id = $1 AND month = $2 ORDER BY category"
      (Database.value owner <> Database.value month)
      budgetRow

-- | The budgets of every month.
allBudgets :: Database -> Owner -> IO [Budget]
allBudgets database = Database.run database . selectBudgets

-- | Records a budget. A limit of zero removes it.
setBudget :: Database -> Owner -> Budget -> IO (Either Refusal ())
setBudget database owner budget = Database.writeFor database owner (Database.query change)
 where
  change
    | budget.limit == Money.zero =
        void $
          Database.execute "DELETE FROM budgets WHERE owner_id = $1 AND month = $2 AND category = $3" place
    | otherwise = upsertBudgets owner [budget]
  place = Database.value owner <> Database.value budget.month <> Database.value budget.category

-- | Gives a month the limits of the last month before it that has any. A limit that the
-- month already has stays as it is.
copyBudgets
  :: Database
  -> Owner
  -> Month
  -- ^ receives the limits
  -> [Category]
  -- ^ may still have a budget
  -> IO (Either Refusal ())
copyBudgets database owner month categories = Database.writeFor database owner $ do
  copied <-
    Database.query $
      Database.execute
        "INSERT INTO budgets (owner_id, month, category, limit_cents)\n\
        \SELECT owner_id, $2, category, limit_cents FROM budgets\n\
        \WHERE owner_id = $1 AND category = ANY($3)\n\
        \  AND month = (SELECT max(month) FROM budgets WHERE owner_id = $1 AND month < $2)\n\
        \ON CONFLICT (owner_id, month, category) DO NOTHING"
        (Database.value owner <> Database.value month <> Database.many categories)
  when (copied == 0) (Database.refuse NothingToCopy)

-- | Records goals and budgets, all of them or none. A goal replaces the one with the same
-- name; the ones that share a name replace each other in order, the oldest first.
importAll :: Database -> Owner -> [NewGoal] -> [Budget] -> IO (Either Refusal ())
importAll database owner newGoals budgets = Database.writeFor database owner $ do
  recorded <- Database.query (selectGoals owner)
  foldM_ (importGoal owner) (byName recorded) newGoals
  Database.query (upsertBudgets owner budgets)
 where
  byName recorded = Map.fromListWith (flip (<>)) [(goal.plan.name, [goal.identifier]) | goal <- recorded]

-- | Records one goal, and gives the goals that the next ones may still replace.
importGoal :: Owner -> Map Text [UUID] -> NewGoal -> Write Refusal (Map Text [UUID])
importGoal owner recorded new = case Map.lookup new.plan.name recorded of
  Just (identifier : others) -> Map.insert new.plan.name others recorded <$ replacePlan owner identifier new.plan
  _ -> recorded <$ Database.query (insertGoal owner Nothing new)

-- | Everything that the owner has, as of a single moment.
backup :: Database -> Owner -> IO Backup
backup database owner =
  Database.run database (Backup <$> selectGoals owner <*> selectContributions <*> selectBudgets owner)
 where
  selectContributions =
    Database.rows
      "SELECT id, goal_id, amount_cents, made_on FROM contributions WHERE owner_id = $1 ORDER BY made_on, id"
      (Database.value owner)
      contributionRow

-- | Replaces everything that the owner has.
restore :: Keeping -> Database -> Owner -> Backup -> IO (Either Refusal ())
restore keeping database owner content = Database.writeOrTry keeping database owner $ do
  for_ ["DELETE FROM goals WHERE owner_id = $1", "DELETE FROM budgets WHERE owner_id = $1"] $ \statement ->
    Database.query (Database.execute statement (Database.value owner))
  restoring "goals" (restoreGoals owner content.goals)
  restoring "contributions" (insertContributions owner content.contributions)
  restoring "budgets" (insertBudgets "" owner content.budgets)
 where
  -- A repeated key is the only thing that the check of the items lets through.
  restoring table action = Database.whenUnique (void action) (Invalid [table])

-- * Statements

goalColumns :: Text
goalColumns = "id, name, kind, target_cents, saved_cents, monthly_cents, deadline, created_on"

selectGoals :: Owner -> Query [Goal]
selectGoals owner =
  Database.rows
    ("SELECT " <> goalColumns <> " FROM goals WHERE owner_id = $1 ORDER BY created_on, id")
    (Database.value owner)
    goalRow

selectGoal :: Owner -> UUID -> Query (Maybe Goal)
selectGoal = selectGoalBy "id"

-- | The goal that an earlier request with the same key recorded.
selectRequested :: Owner -> UUID -> Query (Maybe Goal)
selectRequested = selectGoalBy "request_id"

selectGoalBy :: Text -> Owner -> UUID -> Query (Maybe Goal)
selectGoalBy key owner identifier =
  Database.firstRow
    ("SELECT " <> goalColumns <> " FROM goals WHERE owner_id = $1 AND " <> key <> " = $2")
    (Database.value owner <> Database.value identifier)
    goalRow

findGoal :: Owner -> UUID -> Write Refusal Goal
findGoal owner identifier = Database.query (selectGoal owner identifier) >>= maybe (Database.refuse NotFound) pure

insertGoal :: Owner -> Maybe UUID -> NewGoal -> Query UUID
insertGoal owner request new =
  Database.theRow
    "INSERT INTO goals\n\
    \  (owner_id, request_id, created_on, name, kind, target_cents, saved_cents, monthly_cents, deadline)\n\
    \VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)\n\
    \RETURNING id"
    ( Database.value owner
        <> Database.optional request
        <> Database.value new.createdOn
        <> planValues new.plan
    )
    Database.column

replacePlan :: Owner -> UUID -> Plan -> Write Refusal ()
replacePlan owner identifier plan =
  changesOne $
    Database.execute
      "UPDATE goals\n\
      \SET name = $3, kind = $4, target_cents = $5, saved_cents = $6, monthly_cents = $7, deadline = $8\n\
      \WHERE owner_id = $1 AND id = $2"
      (Database.value owner <> Database.value identifier <> planValues plan)

planValues :: Plan -> Parameters
planValues plan =
  Database.value plan.name
    <> Database.value (Goal.kindCode plan.kind)
    <> Database.value plan.target
    <> Database.value plan.saved
    <> Database.value plan.monthly
    <> Database.optional plan.deadline

restoreGoals :: Owner -> [Goal] -> Query Int
restoreGoals owner items =
  Database.execute
    "INSERT INTO goals\n\
    \  (owner_id, id, created_on, name, kind, target_cents, saved_cents, monthly_cents, deadline)\n\
    \SELECT $1, * FROM unnest($2::uuid[], $3::date[], $4::text[], $5::text[], $6::bigint[], $7::bigint[], $8::bigint[], $9::date[])"
    ( Database.value owner
        <> Database.many (map (.identifier) items)
        <> Database.many (map (.createdOn) items)
        <> Database.many (map (.plan.name) items)
        <> Database.many (map (Goal.kindCode . (.plan.kind)) items)
        <> Database.many (map (.plan.target) items)
        <> Database.many (map (.plan.saved) items)
        <> Database.many (map (.plan.monthly) items)
        <> Database.columns (.plan.deadline) items
    )

isRecorded :: Owner -> Contribution -> Query Bool
isRecorded owner contribution =
  isJust
    <$> Database.firstRow
      "SELECT id FROM contributions WHERE owner_id = $1 AND goal_id = $2 AND id = $3"
      (Database.value owner <> Database.value contribution.goal <> Database.value contribution.identifier)
      (Database.column :: Row UUID)

insertContributions :: Owner -> [Contribution] -> Query Int
insertContributions owner items =
  Database.execute
    "INSERT INTO contributions (owner_id, goal_id, id, amount_cents, made_on)\n\
    \SELECT $1, * FROM unnest($2::uuid[], $3::uuid[], $4::bigint[], $5::date[])"
    ( Database.value owner
        <> Database.many (map (.goal) items)
        <> Database.many (map (.identifier) items)
        <> Database.many (map (.amount) items)
        <> Database.many (map (.madeOn) items)
    )

selectBudgets :: Owner -> Query [Budget]
selectBudgets owner =
  Database.rows
    "SELECT month, category, limit_cents FROM budgets WHERE owner_id = $1 ORDER BY month, category"
    (Database.value owner)
    budgetRow

-- | Records budgets, each one in the place of the budget with the same month and category.
upsertBudgets :: Owner -> [Budget] -> Query ()
upsertBudgets owner budgets =
  void $
    insertBudgets
      "ON CONFLICT (owner_id, month, category) DO UPDATE SET limit_cents = excluded.limit_cents"
      owner
      lastOnes
 where
  -- A statement cannot change the same line twice, so only the last of each place goes.
  lastOnes = Map.elems (Map.fromList [((budget.month, budget.category), budget) | budget <- budgets])

insertBudgets
  :: Text
  -- ^ what to do with a budget that is already there
  -> Owner
  -> [Budget]
  -> Query Int
insertBudgets onConflict owner items =
  Database.execute
    ( "INSERT INTO budgets (owner_id, month, category, limit_cents)\n\
      \SELECT $1, * FROM unnest($2::date[], $3::text[], $4::bigint[])\n"
        <> onConflict
    )
    ( Database.value owner
        <> Database.many (map (.month) items)
        <> Database.many (map (.category) items)
        <> Database.many (map (.limit) items)
    )

-- | Runs a statement about one line, which must be there.
changesOne :: Query Int -> Write Refusal ()
changesOne statement = do
  changed <- Database.query statement
  when (changed == 0) (Database.refuse NotFound)

-- * Lines

goalRow :: Row Goal
goalRow = Goal <$> Database.column <*> planRow <*> Database.column

planRow :: Row Plan
planRow =
  Plan
    <$> Database.column
    <*> Database.parsedColumn "kind of goal" Goal.parseKind
    <*> Database.column
    <*> Database.column
    <*> Database.column
    <*> Database.optionalColumn

contributionRow :: Row Contribution
contributionRow = Contribution <$> Database.column <*> Database.column <*> Database.column <*> Database.column

budgetRow :: Row Budget
budgetRow = Budget <$> Database.column <*> Database.column <*> Database.column
