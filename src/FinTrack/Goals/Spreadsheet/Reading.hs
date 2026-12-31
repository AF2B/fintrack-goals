-- | Reads the goals and the budgets of any spreadsheet. The columns are found by their
-- names, on any sheet.
module FinTrack.Goals.Spreadsheet.Reading
  ( Content (..)
  , readFrom
  )
where

import Control.Monad (void)
import Data.Bifunctor (first)
import Data.ByteString (ByteString)
import Data.Either (partitionEithers)
import Data.Map.Strict (Map)
import Data.Map.Strict qualified as Map
import Data.Maybe (catMaybes, fromMaybe, isNothing, mapMaybe)
import Data.Text (Text)
import Data.Text qualified as Text
import FinTrack.Calendar (Date)
import FinTrack.Category (Category)
import FinTrack.Category qualified as Category
import FinTrack.Goals.Budget (Budget (..), KnownCategory (..), isLimit)
import FinTrack.Goals.Goal (Draft (..), Kind (..), NewGoal (..))
import FinTrack.Goals.Goal qualified as Goal
import FinTrack.Goals.Spreadsheet.Columns (Column (..))
import FinTrack.Goals.Spreadsheet.Columns qualified as Columns
import FinTrack.Money (Cents)
import FinTrack.Money qualified as Money
import FinTrack.Service.Problem (LineError (..), Place (..))
import FinTrack.Table (Cell (..), Row (..), Sheet (..), explain, readSheets)
import FinTrack.Table.Amount qualified as Amount
import FinTrack.Table.Date qualified as Date
import FinTrack.Table.Header (Header)
import FinTrack.Table.Header qualified as Header
import FinTrack.Table.Name (fold)

-- | What a file holds.
data Content = Content
  { goals :: [NewGoal]
  , budgets :: [Budget]
  }
  deriving stock (Eq, Show)

instance Semigroup Content where
  left <> right = Content{goals = left.goals <> right.goals, budgets = left.budgets <> right.budgets}

instance Monoid Content where
  mempty = Content{goals = [], budgets = []}

-- | Reads a file, all of it or nothing.
readFrom
  :: [KnownCategory]
  -- ^ the categories of the owner, removed ones too: a budget must have one of them, by
  -- name or by identifier
  -> Date
  -- ^ given to a goal that does not say when it was created
  -> ByteString
  -> Either [LineError] Content
  -- ^ every problem, or what the file holds
readFrom known today content = do
  sheets <- first (wholeFile . explain) (readSheets content)
  case mapMaybe (readSheet (categoriesByName known) today) sheets of
    [] ->
      Left (wholeFile "nenhuma aba tem metas (nome e valor alvo) nem envelopes (categoria, mês e limite)")
    found -> gathered found >>= notEmpty . mconcat
 where
  notEmpty found
    | null found.goals && null found.budgets = Left (wholeFile "a planilha não tem metas nem envelopes")
    | otherwise = Right found

-- | A problem that is not in one line.
wholeFile :: Text -> [LineError]
wholeFile problem = [LineError{place = InSheet "", line = 0, column = problem}]

-- | Everything that was read, or every problem.
gathered :: [Either [LineError] a] -> Either [LineError] [a]
gathered results = case partitionEithers results of
  ([], values) -> Right values
  (problems, _) -> Left (concat problems)

-- | Reads a sheet, or gives nothing when it is about something else. A budget has a month,
-- which no goal has, so it is looked for first.
readSheet :: Map Text Category -> Date -> Sheet -> Maybe (Either [LineError] Content)
readSheet categories today sheet = case (find [Columns.category, Columns.month, Columns.limit], find [Columns.name, Columns.target]) of
  (Just header, _) -> Just ((\budgets -> mempty{budgets}) <$> readBudgets categories sheet header)
  (Nothing, Just header) -> Just ((\goals -> mempty{goals}) <$> readGoals today sheet header)
  (Nothing, Nothing) -> Nothing
 where
  find columns = Header.find (\header -> all (Header.hasColumn header . (.names)) columns) sheet

readGoals :: Date -> Sheet -> Header -> Either [LineError] [NewGoal]
readGoals today sheet header = gathered (map readLine (filter isGoal (Header.rowsBelow header)))
 where
  cell = cellIn header
  isGoal row = not (isBlank [Columns.name, Columns.kind] row || isSum row)
  isSum row = Columns.isTotal (cell Columns.name row).text && isBlank [Columns.kind, Columns.deadline] row
  isBlank columns row = all (\column -> Text.null (cell column row).text) columns

  amounts =
    Amount.conventionOf
      (mapMaybe (positionIn header) [Columns.target, Columns.saved, Columns.monthly])
      sheet
  amountIn column row = amountOf amounts (cell column row)
  dates column = maybe Date.brazilian (`Date.conventionOf` sheet) (positionIn header column)

  readLine row = case (Goal.check draft, deadline, createdOn) of
    (Right plan, Readable _, Readable day) -> Right NewGoal{plan, createdOn = fromMaybe today day}
    (checked, _, _) ->
      Left . map (problemIn sheet header row) $
        either (map columnOf) (const []) checked
          <> [Columns.deadline | Unreadable <- [void deadline]]
          <> [Columns.created | Unreadable <- [void createdOn]]
   where
    deadline = reading (Date.parseMonth (dates Columns.deadline)) (cell Columns.deadline row)
    createdOn = reading (Date.parse (dates Columns.created)) (cell Columns.created row)
    draft =
      Draft
        { name = (cell Columns.name row).text
        , kind = kindOf row
        , target = amountIn Columns.target row
        , saved = amountIn Columns.saved row
        , monthly = amountIn Columns.monthly row
        , deadline = case deadline of
            Readable month -> month
            Unreadable -> Nothing
        }

  -- In a file without that column, every goal is something to buy: the person can change
  -- it later.
  kindOf row
    | Header.hasColumn header Columns.kind.names = Columns.kindNamed (cell Columns.kind row).text
    | otherwise = Just Purchase

-- | A cell that may be empty.
data Reading a
  = Readable (Maybe a)
  | Unreadable
  deriving stock (Functor)

reading :: (Cell -> Maybe a) -> Cell -> Reading a
reading parse cell
  | Text.null cell.text = Readable Nothing
  | otherwise = maybe Unreadable (Readable . Just) (parse cell)

-- | The column of a field of a goal.
columnOf :: Text -> Column
columnOf = \case
  "name" -> Columns.name
  "kind" -> Columns.kind
  "saved_cents" -> Columns.saved
  "monthly_cents" -> Columns.monthly
  _ -> Columns.target

readBudgets :: Map Text Category -> Sheet -> Header -> Either [LineError] [Budget]
readBudgets categories sheet header = gathered (map readLine (filter isBudget (Header.rowsBelow header)))
 where
  cell = cellIn header
  isBudget row = not (Text.null name && Text.null month || Columns.isTotal name && Text.null month)
   where
    name = (cell Columns.category row).text
    month = (cell Columns.month row).text

  amounts = Amount.conventionOf (mapMaybe (positionIn header) [Columns.limit]) sheet
  dates = maybe Date.brazilian (`Date.conventionOf` sheet) (positionIn header Columns.month)

  readLine row = case (month, category, isLimit limit) of
    (Just validMonth, Just validCategory, True) -> Right Budget{month = validMonth, category = validCategory, limit}
    (_, _, hasLimit) ->
      Left . map (problemIn sheet header row) . catMaybes $
        [ if isNothing month then Just Columns.month else Nothing
        , if isNothing category then Just Columns.category else Nothing
        , if hasLimit then Nothing else Just Columns.limit
        ]
   where
    month = Date.parseMonth dates (cell Columns.month row)
    category = Map.lookup (categoryKey (cell Columns.category row).text) categories
    limit = amountOf amounts (cell Columns.limit row)

-- | Finds a category by its identifier, which the files of FinTrack have, and by its name.
-- A removed one gives way to a current one with the same name.
categoriesByName :: [KnownCategory] -> Map Text Category
categoriesByName known = Map.fromList (concatMap named [True, False] <> map coded known)
 where
  named isRemoved =
    [ (categoryKey one.info.label, one.info.category)
    | one <- known
    , one.isRemoved == isRemoved
    , not (Text.null one.info.label)
    ]
  coded one = (categoryKey (Category.code one.info.category), one.info.category)

-- | Keeps a name that has only symbols, such as an emoji.
categoryKey :: Text -> Text
categoryKey label = if Text.null folded then Text.strip label else folded
 where
  folded = fold label

-- | An empty cell is zero. What cannot be read is an amount that no rule accepts.
amountOf :: Amount.Convention -> Cell -> Cents
amountOf convention cell
  | Text.null cell.text = Money.zero
  | otherwise = fromMaybe (Money.cents (-1)) (Amount.parse convention cell)

cellIn :: Header -> Column -> Row -> Cell
cellIn header column = Header.cellOf header column.names

positionIn :: Header -> Column -> Maybe Int
positionIn header column = Header.position header column.names

-- | Names the column as the file does, or by its usual name when the file does not have it.
problemIn :: Sheet -> Header -> Row -> Column -> LineError
problemIn sheet header row column =
  LineError
    { place = InSheet sheet.name
    , line = row.number
    , column = fromMaybe column.usual (Header.titleOf header column.names)
    }
