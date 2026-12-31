# M2 开发快照的新增公开声明（69dcbcbc62b9）

对照 [v0.1.0](https://github.com/SisyphusSQ/guanchao-go/tree/v0.1.0) 与 [69dcbcbc62b9](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61)。按包查找新增入口及方法，原有类型增加的字段单列。新增类型的字段、泛型约束和签名见各包的快照源码。移除项和迁移步骤见[迁移指南](migration.md)，口径、证据和已知限制见[差异说明](api-changes.md)。

这里列出软件声明。数据产品是否可在线使用还取决于授权、适用环境和实际覆盖。

## 原有包

在 42 个原有包中，12 个包没有新增直接声明或字段。对应包为 `admission`、`calendar/szse`、`heat`、`indicator`、`longbridge`、`providertest`、`stock/ddbsample`、`stock/minutecsv`、`stock/sh1`、`stock/tradecsv`、`table`、`tdx`。

### [`guanchao`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61) · 34 项

- 类型 `AccessToken`、`Diagnostic`、`Environment`、`HTTPWindow`、`Offering`、`QualityProvider`、`QueryIssue`、`RecordDiagnostic`、`RecordQuality`、`TokenSource`
- 函数 `Diagnose`、`NewTokenSource`、`RegisterFor`、`WithEnvironment`、`WithHTTPJSONToken`、`WithHTTPQuota`
- 方法 `(*Client).Discover`、`AccessToken.GoString`、`AccessToken.String`、`Page.Diagnose`、`TokenSource.Revoke`、`TokenSource.Token`
- 原类型新增字段 `SourceContract.Delay`
- 常量 `Local`、`Offline`、`RejectDelay`、`Scheduled`、`Server`
- 变量 `ErrBatchStopped`、`ErrCredentialExpired`、`ErrCredentialMissing`、`ErrCredentialRefresh`、`ErrCredentialRevoked`、`ErrPermissionDenied`

### [`ashareminute`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/ashareminute) · 4 项

- 类型 `Session`
- 方法 `(*Snapshot).QuerySession`
- 常量 `Afternoon`、`Morning`

### [`bond`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/bond) · 2 项

- 方法 `(*Curves).RegisterCurvesFor`、`(*Curves).RegisterSpreadsFor`

### [`calendar`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/calendar) · 1 项

- 方法 `(*Calendar).RegisterFor`

### [`content`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/content) · 3 项

- 函数 `CheckTranscript`、`RegisterRemoteFor`
- 方法 `Resource.Validate`

### [`derivative`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/derivative) · 5 项

- 方法 `(*Catalog).RegisterContractsFor`、`(*Catalog).RegisterSessionsFor`、`(*FutureSnapshots).RegisterSnapshotsFor`、`(*Futures).RegisterDailyFor`、`(*Metals).RegisterHistoryFor`

### [`disclosure`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/disclosure) · 22 项

- 类型 `Action`、`Change`、`ChangePage`、`Checkpoint`、`DocumentRequest`、`HistoryQuery`、`Revision`、`StockNotice`
- 函数 `ParseCheckpoint`
- 方法 `(*Index).Changes`、`(*Index).History`、`(*Index).RegisterHintsFor`、`(*Index).RegisterNoticesFor`、`(*Index).StockNotices`、`Change.Key`、`Checkpoint.GoString`、`Checkpoint.MarshalBinary`、`Checkpoint.String`、`Item.Resource`
- 原类型新增字段 `Record.FirstCollected`、`Record.Reason`
- 常量 `Replacement`

### [`equity`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/equity) · 12 项

- 方法 `(*Book).RegisterEventsFor`、`(*Book).RegisterPlansFor`、`(*CapitalBook).RegisterSharesFor`、`(*CapitalBook).RegisterUnlocksFor`、`(*OwnershipBook).RegisterBuybacksFor`、`(*OwnershipBook).RegisterHoldingsFor`、`(*OwnershipBook).RegisterPledgesFor`
- 原类型新增字段 `HoldingChange.Role`、`Notice.Collected`、`Notice.Withdrawn`、`Plan.Collected`
- 变量 `ErrBuybackInterrupted`

### [`etf`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/etf) · 25 项

- 类型 `CloseRequest`、`ListingRequest`、`QuoteRequest`、`ReportedClose`、`ReportedListing`、`ReportedPremium`、`ReportedQuote`
- 函数 `NewCaptured`、`ReferenceEndpoint`、`ReportedCloseEndpoint`、`ReportedListingEndpoint`、`ReportedQuoteEndpoint`、`ResolveListing`
- 方法 `(*Book).Reference`、`(*Book).RegisterPremiumFor`、`(*Book).RegisterQuoteFor`、`(*Book).RegisterReference`、`(*Book).RegisterReferenceFor`、`(*Book).RegisterSharesFor`、`Premium.Difference`、`Premium.ObservationGap`、`QuoteRequest.Validate`、`ReportedQuote.ResolveListing`
- 常量 `MissingClose`、`NotReceived`

### [`finance`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/finance) · 19 项

- 类型 `ClosingTotals`、`Edition`、`EditionQuery`
- 函数 `EditionHistory`
- 方法 `(*Book).RegisterPeriodsFor`、`(*Book).RegisterRatiosFor`、`(*Book).RegisterSnapshotsFor`、`(*Book).RegisterStatementsFor`、`(*Disclosures).RegisterFlashFor`、`(*Disclosures).RegisterGuidanceFor`、`(*Index).RegisterFor`、`(*Valuations).RegisterFor`、`Edition.Filing`、`Statement.BalanceDifference`、`Statement.CashBalanceDifference`、`Statement.CashFlowDifference`
- 原类型新增字段 `Notice.Withdrawn`、`PricingInputs.Totals`、`Repricing.Totals`

### [`flow`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/flow) · 23 项

- 类型 `BlockMoney`、`BlockProof`、`ConnectDisclosure`、`ReportedBlock`、`ReportedListing`、`ReportedMargin`、`ReportedSeat`、`SeatProof`、`TradingDayQuery`、`TradingRow`
- 函数 `ReportedBlockEndpoint`、`ReportedListingEndpoint`、`ReportedMarginEndpoint`、`ReportedSeatEndpoint`
- 方法 `(*BlockSource).RegisterFor`、`(*HolderSource).RegisterCountsFor`、`(*HolderSource).RegisterPositionsFor`、`(*LeaderSource).RegisterFor`、`(*MarginSource).RegisterFor`、`Channel.Disclosure`、`ReportedBlock.BlockInput`、`ReportedMargin.WithDisclosure`、`ReportedSeat.BoardInput`

### [`fund`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/fund) · 22 项

- 类型 `ManagerHistory`、`ManagerPosition`、`ManagerState`、`ManagerTerm`、`ReportedNAV`、`Size`、`SizeChange`、`SizeReport`
- 函数 `CompareSize`
- 方法 `(*Directory).RegisterFor`、`(*Holdings).RegisterFor`、`(*NAV).RegisterNAVFor`、`(*NAV).RegisterRankFor`、`ManagerHistory.Lookup`、`ReportedNAV.Disclose`
- 常量 `ManagerDeparted`、`ManagerServing`、`ManagerUnconfirmed`、`ManagerUpcoming`
- 变量 `ErrManagerCoverage`、`ErrMissingSize`、`ErrSizeScope`

### [`fx`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/fx) · 5 项

- 类型 `Reference`
- 方法 `(*Book).RegisterFixingsFor`、`(*Book).RegisterQuotesFor`、`Pair.Validate`、`Reference.Convert`

### [`index`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/index) · 43 项

- 类型 `AliasPeriod`、`Freshness`、`IntradayPoint`、`IntradayRequest`、`Observation`、`Profile`、`QuoteRequest`、`ReportedDailyRequest`、`ReportedDay`、`ReportedQuote`
- 函数 `DetailEndpoint`、`IntradayEndpoint`、`ListEndpoint`、`MissingMinutes`、`ReportedDailyEndpoint`、`ReportedQuoteEndpoint`、`RollingDaysEndpoint`
- 方法 `(*Directory).RegisterDailyFor`、`(*Directory).RegisterDirectoryFor`、`(*Directory).RegisterHistoryFor`、`(*Directory).RegisterMembersFor`、`(*Directory).RegisterValuationsFor`、`(*Directory).RegisterWeightsFor`、`Observation.AgeAt`、`QuoteRequest.Validate`、`ReportedDailyRequest.Validate`、`ReportedQuote.Change`、`ReportedQuote.FreshnessAt`
- 原类型新增字段 `Composition.WeightDenominator`、`Info.AliasPeriods`、`Info.BaseDate`、`Info.History`、`Info.Publisher`、`Query.Name`、`Query.Publisher`、`Ratios.PE`、`WeightFile.Denominator`、`WeightSet.Denominator`
- 常量 `FreshnessUnknown`、`InWindow`、`PE`、`Stale`
- 变量 `ErrUnverifiedTurnover`

### [`interaction`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/interaction) · 7 项

- 方法 `(*Index).RegisterQAFor`、`(*Index).RegisterSurveysFor`、`Message.Withdrawn`、`Report.Minutes`
- 原类型新增字段 `Version.Withdrawn`
- 常量 `QuestionWithdrawn`、`RepliesWithdrawn`

### [`macro`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/macro) · 6 项

- 类型 `NamedPlan`、`Plan`
- 函数 `ReadICalendar`、`ReadNamedICalendar`
- 方法 `(*Calendar).RegisterFor`、`(*Catalog).RegisterFor`

### [`macro/credit`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/macro/credit) · 3 项

- 方法 `(*Book).RegisterCreditFor`、`(*Book).RegisterMoneyFor`
- 常量 `M1`

### [`model`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/model) · 3 项

- 函数 `ErrorKinds`
- 方法 `Conversion.Validate`、`VersionTimes.AvailableAt`

### [`moneytree`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/moneytree) · 6 项

- 类型 `DailyReference`、`HistoricalCNY`
- 函数 `DailyReferenceEndpoint`、`NewDirectoryClient`、`NewFactorClient`、`NewHistoricalClient`

### [`news`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/news) · 17 项

- 类型 `DatePosition`、`Milestones`、`PolicyFilter`、`Regulation`
- 函数 `PolicyEndpoint`
- 方法 `(*Index).RegisterFlashFor`、`(*Index).RegisterPolicy`、`(*Index).RegisterPolicyFor`、`(*Index).RegisterStockFor`、`Regulation.On`
- 原类型新增字段 `Entry.Regulation`、`Query.PolicyFilter`
- 常量 `Policy`、`Reached`、`Unspecified`、`Upcoming`
- 变量 `ErrPolicyNumber`

### [`pcf`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/pcf) · 11 项

- 类型 `Archive`、`ArchiveFile`、`ArchivedBasket`、`Edition`、`HistoryQuery`
- 函数 `HistoryEndpoint`、`NewArchive`、`RegisterFor`
- 方法 `(*Archive).Lookup`、`(*Archive).RegisterFor`
- 变量 `ErrNotReceived`

### [`rate`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/rate) · 3 项

- 方法 `(*Book).RegisterLPRFor`、`(*Book).RegisterRepoFor`、`(*Book).RegisterShiborFor`

### [`research`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/research) · 5 项

- 类型 `Document`
- 方法 `(*ConsensusIndex).RegisterFor`、`(*Forecasts).RegisterFor`、`(*Index).RegisterSearchFor`、`(*Index).Resource`

### [`sector`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/sector) · 4 项

- 方法 `(*Directory).RegisterHistoryFor`、`(*Directory).RegisterMembersFor`
- 原类型新增字段 `Header.Collected`、`View.Withdrawals`

### [`security`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/security) · 44 项

- 类型 `Company`、`CompanyQuery`、`CompanyStock`、`HistoricalStock`、`StockListConfig`、`StockListRequest`、`StockProfile`、`Warning`、`WarningAction`、`WarningBook`、`WarningState`
- 函数 `CompanyAt`、`FindStock`、`NewWarningBook`、`StockDetailEndpoint`、`StockListEndpoint`、`WarningEndpoint`
- 方法 `(*Directory).RegisterFor`、`(*Halts).RegisterFor`、`(*History).RegisterListingFor`、`(*History).RegisterRiskFor`、`(*History).StockAt`、`(*History).StockPool`、`(*IPOCalendar).RegisterFor`、`(*Universe).RegisterFor`、`(*WarningBook).Lookup`、`(*WarningBook).Register`、`(*WarningBook).RegisterFor`、`StockListConfig.GoString`
- 方法（续） `StockListConfig.String`
- 原类型新增字段 `IPOEvent.Collected`、`IPOEvent.Instrument`、`IPOEvent.IssueCode`、`IPOEvent.SubscriptionCode`
- 常量 `IPOCanceled`、`IPOPostponed`、`IPOSuspended`、`IssueDate`、`WarningAbsent`、`WarningApplied`、`WarningCleared`、`WarningContinued`、`WarningRemoved`
- 变量 `ErrUnverifiedStockCount`

### [`signal`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/signal) · 21 项

- 类型 `BreadthBasis`、`BreadthCounts`、`BreadthQuery`、`BreadthState`、`BreadthStock`、`LimitObservation`、`MarketBreadth`、`RegulationFile`、`RegulationIndex`、`VenueBreadth`
- 函数 `AnalyzeBreadth`、`ReadRegulation`
- 方法 `(*RegulationIndex).Events`、`(*RegulationIndex).Watch`
- 常量 `BreadthDown`、`BreadthFlat`、`BreadthHalted`、`BreadthMissing`、`BreadthNoBase`、`BreadthNoTrade`、`BreadthUp`

### [`stock`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/stock) · 65 项

- 类型 `DailyBatchItem`、`FlowBasis`、`HistoricalDailyRequest`、`HistoricalDailyResult`、`IntradayPoint`、`IntradayRequest`、`IntradaySeries`、`MinuteHistoryAlignment`、`MinuteHistoryRequest`、`MinuteSlot`、`MinuteTerms`、`PriceMeaning`
- 类型（续） `ReportedBatch`、`ReportedBook`、`ReportedBookRequest`、`ReportedChunk`、`ReportedCoverage`、`ReportedItem`、`ReportedLevel`、`ReportedMinuteBar`、`ReportedMode`、`ReportedQuote`、`ReportedSnapshot`、`ReportedSnapshotRequest`
- 类型（续） `ReportedValue`、`ReportedVenue`
- 函数 `AlignIntraday`、`AlignMinuteHistory`、`IntradayEndpoint`、`MinuteHistoryEndpoint`、`NewCollectedBarSource`、`NewCollectedDailySource`、`QueryDailyBatch`、`QueryHistoricalDaily`、`QueryReportedBatch`、`QueryReportedSnapshot`、`ReportedBatchEndpoint`、`ReportedBookEndpoint`
- 函数（续） `ReportedMarketEndpoint`、`ReportedQuoteEndpoint`、`SplitDaily`
- 方法 `(*BarSource).RegisterFor`、`(*DailySource).RegisterFor`、`(*EventSource).RegisterFor`、`(*FieldError).FieldName`、`(*QuoteFieldError).FieldName`、`(*QuoteSource).RegisterFor`、`DailyBar.RecordQuality`、`DailyBatchItem.GoString`、`DailyBatchItem.String`、`DailyInput.RecordQuality`、`MinuteHistoryRequest.Validate`、`Quote.RecordQuality`
- 方法（续） `ReportedBook.CompareLast`、`ReportedQuote.AgeAt`、`ReportedQuote.FreshnessAt`、`ReportedValue.Convert`
- 原类型新增字段 `Bar.InProgress`
- 常量 `CumulativeFlow`、`IntervalFlow`、`MarketBatches`、`MarketPool`、`MinuteClose`、`PointPrice`
- 变量 `ErrSnapshotBudget`

### [`stock/adjust`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/stock/adjust) · 7 项

- 类型 `DistributionBasis`、`SnapshotQuery`
- 函数 `Preview`、`SnapshotEndpoint`
- 方法 `(*FactorBook).RegisterFor`、`SnapshotQuery.Dates`
- 原类型新增字段 `ExDate.Distribution`

### [`stock/reconcile`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/stock/reconcile) · 14 项

- 类型 `Delta`、`History`、`HistorySource`、`Sample`、`ScopeMatch`、`Terms`、`WindowPair`
- 函数 `BarPairs`、`DailyPairs`
- 方法 `History.GoString`、`History.String`
- 常量 `DifferentScope`、`SameScope`、`UnknownScope`

### [`tickflow`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/tickflow) · 52 项

- 类型 `BeijingBar`、`BeijingSeries`、`DepthConfig`、`ETFDirectoryConfig`、`ETFHistoryConfig`、`ETFQuoteConfig`、`IndexConfig`、`IndexQuoteConfig`、`MarketQuoteConfig`、`MinuteHistoryConfig`、`OverseasHistoryConfig`、`QuoteConfig`
- 类型（续） `StockAccountConfig`、`StockPool`
- 函数 `BeijingBarsEndpoint`、`NewBeijingClient`、`NewDepthClient`、`NewDirectoryClient`、`NewETFDirectoryClient`、`NewETFHistoryClient`、`NewETFQuoteClient`、`NewIndexClient`、`NewIndexHistoryClient`、`NewIndexQuoteClient`、`NewIntradayClient`、`NewMarketQuoteClient`
- 函数（续） `NewMinuteHistoryClient`、`NewOverseasHistoryClient`、`NewOverseasWatchlistClient`、`NewQuoteClient`、`NewStockPoolClient`、`StockPoolMembersEndpoint`、`StockPoolsEndpoint`
- 方法 `ETFDirectoryConfig.GoString`、`ETFDirectoryConfig.String`、`ETFHistoryConfig.GoString`、`ETFHistoryConfig.String`、`ETFQuoteConfig.GoString`、`ETFQuoteConfig.String`、`IndexConfig.GoString`、`IndexConfig.String`、`IndexQuoteConfig.GoString`、`IndexQuoteConfig.String`、`MinuteHistoryConfig.GoString`、`MinuteHistoryConfig.String`
- 方法（续） `OverseasHistoryConfig.GoString`、`OverseasHistoryConfig.String`、`QuoteConfig.GoString`、`QuoteConfig.String`、`StockAccountConfig.GoString`、`StockAccountConfig.String`
- 常量 `QuoteVersion`

## 新增包

### [`ashareapi`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/ashareapi) · 139 项

- 类型 `AccountConfig`、`AccountDelivery`、`AuctionPhase`、`AuctionPoint`、`AuctionQuery`、`AuctionReport`、`BreadthBucket`、`BreadthQuery`、`CommodityDay`、`CommoditySeries`、`Config`、`ConsensusPeriod`
- 类型（续） `ConsensusSnapshot`、`ContractReference`、`ETFMinuteQuery`、`ETFPoint`、`FlashItem`、`FlashKey`、`FlashQuery`、`LargeTrade`、`LargeTradeCounts`、`LargeTradeQuery`、`NewsItem`、`NoticeChange`
- 类型（续） `NoticeDetail`、`NoticeDetailQuery`、`NoticeItem`、`NoticeList`、`OverseasPrice`、`OverseasSymbol`、`Product`、`RegularPrice`、`ReportItem`、`ReportListQuery`、`ReportSubject`、`ReportText`
- 类型（续） `ReportTextQuery`、`ReportedBreadth`、`SectorBoardQuery`、`SectorBoardRow`、`SectorClosingBasis`、`SectorDays`、`SectorMinuteQuery`、`SectorPoint`、`SectorPrice`、`StockNewsQuery`、`StockNoticeQuery`、`TradeDate`
- 函数 `AuctionEndpoint`、`BreadthEndpoint`、`CommodityEndpoint`、`CompareNotices`、`ConsensusEndpoint`、`ETFMinuteEndpoint`、`FlashBoundary`、`FlashEndpoint`、`LargeTradeEndpoint`、`LatestRegular`、`NewAccountClient`、`NewClient`
- 函数（续） `NoticeDetailEndpoint`、`OverseasEndpoint`、`ReportListEndpoint`、`ReportTextEndpoint`、`RetryAfter`、`SectorBoardEndpoint`、`SectorDailyEndpoint`、`SectorMinuteEndpoint`、`SectorQuoteEndpoint`、`StockNewsEndpoint`、`StockNoticeEndpoint`、`TradeCalendarEndpoint`
- 方法 `(*NoticeDetail).UnmarshalJSON`、`(*ReportText).UnmarshalJSON`、`AccountConfig.GoString`、`AccountConfig.String`、`Config.GoString`、`Config.String`、`ETFPoint.MinuteLabel`、`FlashItem.Key`、`NoticeDetail.GoString`、`NoticeDetail.String`、`NoticeDetail.Text`、`NoticeItem.DetailQuery`
- 方法（续） `NoticeList.Validate`、`ReportItem.TextQuery`、`ReportText.GoString`、`ReportText.String`、`ReportText.Text`、`SectorBoardRow.CompareDaily`、`SectorBoardRow.GoString`、`SectorBoardRow.String`、`SectorPoint.MinuteLabel`
- 常量 `Apple`、`AuctionCancelable`、`AuctionCutoff`、`AuctionLocked`、`COMEXCopper`、`COMEXGold`、`CommodityBar`、`DowJones`、`ETFMinute`、`ETFQuote`、`IndexMinute`、`IndexRollingDays`
- 常量（续） `LargeTrades`、`MainlandQuote`、`MarketBreadth`、`MarketFlash`、`NasdaqComposite`、`NoticeDetails`、`OpeningAuction`、`OpeningHistory`、`OpeningVolume`、`OverseasQuote`、`QuoteVersion`、`ResearchLists`
- 常量（续） `ResearchTexts`、`SP500`、`SectorBoard`、`SectorDaily`、`SectorMinute`、`SectorQuote`、`Source`、`StockConsensus`、`StockMinute`、`StockNews`、`StockNotices`、`StockOrderBook`
- 常量（续） `Tencent`、`TradeCalendar`、`USIndexCalendar`、`WTICrude`
- 变量 `ErrBreadthCoverage`、`ErrConsensusBasis`、`ErrReportVersion`、`ErrSectorBasis`、`ErrSectorBoardScope`、`ErrUnidentifiedContract`

### [`asharehub`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/asharehub) · 33 项

- 类型 `BasketQuery`、`BasketRow`、`Config`、`DayQuery`、`Participant`、`ParticipantQuery`、`Position`、`Product`、`Survey`、`SurveyQuery`
- 函数 `BasketEndpoint`、`NewClient`、`ParticipantEndpoint`、`SurveyEndpoint`
- 方法 `(*Survey).UnmarshalJSON`、`Config.GoString`、`Config.String`、`Survey.GoString`、`Survey.Minutes`、`Survey.ParticipantQuery`、`Survey.String`
- 常量 `BlockTrades`、`InstitutionalSurveys`、`ShanghaiBasket`、`ShenzhenBasket`、`Source`、`SurveyParticipants`、`TopInst`、`TopList`
- 变量 `ErrBasketCount`、`ErrBasketScope`、`ErrParticipantCount`、`ErrUnversionedPages`

### [`bea`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/bea) · 10 项

- 类型 `Config`、`Event`、`Observation`、`ScheduleQuery`
- 函数 `History`、`NewClient`、`ScheduleEndpoint`
- 方法 `Config.GoString`、`Config.String`
- 常量 `Source`

### [`calendar/cn`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/calendar/cn) · 1 项

- 函数 `Plan`

### [`chinadata`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/chinadata) · 9 项

- 类型 `Observation`、`Product`
- 函数 `ReadMonthly`
- 常量 `M1YoY`、`M2Balance`、`NewRMBLoans`、`Source`、`TSFFlow`、`TSFStock`

### [`cnb`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/cnb) · 11 项

- 类型 `Config`、`Observation`、`Query`
- 函数 `NewClient`、`ReferenceEndpoint`
- 方法 `Config.GoString`、`Config.String`
- 常量 `Attribution`、`Counter`、`Market`、`Source`

### [`ecb`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/ecb) · 10 项

- 类型 `Config`、`Observation`、`Query`
- 函数 `NewClient`、`ReferenceEndpoint`
- 方法 `Config.GoString`、`Config.String`
- 常量 `Base`、`Market`、`Source`

### [`fed`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/fed) · 10 项

- 类型 `Config`、`Query`、`Release`
- 函数 `NewClient`、`Page`、`PressEndpoint`
- 方法 `Config.GoString`、`Config.String`
- 常量 `Attribution`、`Source`

### [`hscloud`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/hscloud) · 39 项

- 类型 `Authorize`、`Config`、`Decoder`、`DirectoryMatch`、`DirectoryRequest`、`DocumentRequest`、`Entry`、`File`、`Grant`、`Location`、`MarketEntry`、`MarketPage`
- 类型（续） `MarketRequest`、`Product`、`Reference`、`Selection`、`StockPage`、`Text`
- 函数 `CompareDirectories`、`DirectoryEndpoint`、`LocationEndpoint`、`MarketEndpoint`、`NewClient`、`TextEndpoint`
- 方法 `(*Location).UnmarshalJSON`、`(*Text).UnmarshalJSON`、`Config.GoString`、`Config.String`、`Location.GoString`、`Location.String`、`Location.Target`、`Text.GoString`、`Text.Read`、`Text.String`
- 常量 `Locations`、`MarketOriginals`、`Originals`、`Source`、`Texts`

### [`lawstar`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/lawstar) · 8 项

- 类型 `Change`、`Level`、`Page`、`Reference`
- 函数 `ReadChanges`
- 方法 `Change.CheckReference`、`Page.GoString`、`Page.String`

### [`lixinger`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/lixinger) · 77 项

- 类型 `Allotment`、`CapitalField`、`Config`、`EquityChange`、`FundCodes`、`FundDailyQuery`、`FundHolding`、`FundHoldingQuery`、`FundManager`、`FundManagerHistory`、`FundNAV`、`FundProfile`
- 类型（续） `FundQuery`、`FundReference`、`FundSize`、`HolderObservation`、`HolderRow`、`MacroQuery`、`OwnershipRow`、`Product`、`Query`、`ReportedCredit`、`ReportedRate`、`ShareChange`
- 类型（续） `SharePledge`、`ShareholderNumber`、`UnlockOutlook`
- 函数 `AllotmentEndpoint`、`EquityChangeEndpoint`、`ExecutiveChangeEndpoint`、`FundEndpoint`、`FundHoldingEndpoint`、`FundManagerEndpoint`、`FundNetValueEndpoint`、`FundProfileEndpoint`、`FundSizeEndpoint`、`FundTotalNetValueEndpoint`、`InterestRateEndpoint`、`MajorChangeEndpoint`
- 函数（续） `MajorityShareholderEndpoint`、`MoneySupplyEndpoint`、`NewClient`、`RMBLoansEndpoint`、`SharePledgeEndpoint`、`ShareholderNumberEndpoint`、`SocialFinancingEndpoint`、`TreasuryYieldEndpoint`、`UnlockOutlookEndpoint`、`UnrestrictedShareholderEndpoint`
- 方法 `Config.GoString`、`Config.String`、`FundSize.Measure`、`ReportedCredit.Normalize`、`ReportedRate.Percent`
- 常量 `Allotments`、`EquityChanges`、`ExecutiveChanges`、`FundHoldings`、`FundManagers`、`FundNetValues`、`FundProfiles`、`FundSizes`、`FundTotalNetValues`、`Funds`、`InterestRates`、`MajorChanges`
- 常量（续） `MajorityShareholders`、`MoneySupply`、`NationalDebt`、`RMBLoans`、`SharePledges`、`ShareholderNumbers`、`SocialFinancing`、`Source`、`UnlockOutlooks`、`UnrestrictedShareholders`
- 变量 `ErrFundSnapshot`

### [`massive`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/massive) · 17 项

- 类型 `Config`、`Contract`、`Grant`、`Product`、`Query`、`Session`、`Terms`
- 函数 `ContractEndpoint`、`NewClient`、`SessionEndpoint`
- 方法 `Config.GoString`、`Config.String`
- 常量 `COMEX`、`Contracts`、`NYMEX`、`Sessions`、`Source`

### [`meoz`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/meoz) · 75 项

- 类型 `Announcement`、`HistoryConfig`、`HistoryPage`、`HistoryPosition`、`HistoryQuery`、`IntradayCenter`、`IntradayConfig`、`Level2Comparison`、`Level2Kind`、`Level2Query`、`ListingQuery`、`MonitorConfig`
- 类型（续） `MonitorQuery`、`NameChange`、`NameChangeQuery`、`NewShare`、`NewShareQuery`、`Page`、`Product`、`QAQuery`、`RawPE`、`ReportedListing`、`ReportedMonitor`、`ReportedNewShare`
- 类型（续） `ReportedQA`、`ReportedST`、`ReportedSuspension`、`StockDayQuery`、`Suspension`
- 函数 `AnnouncementEndpoint`、`CompareLevel2`、`Level2TradeEndpoint`、`ListingEndpoint`、`MonitorEndpoint`、`NameChangeEndpoint`、`NewHistoryClient`、`NewIntradayClient`、`NewMonitorClient`、`NewShareEndpoint`、`QAEndpoint`、`ReadAnnouncements`
- 函数（续） `ReadMonitor`、`ReadNameChanges`、`ReadNewShares`、`ReadQA`、`ReadSuspensions`、`STEndpoint`、`SuspensionEndpoint`
- 方法 `(*ReportedQA).UnmarshalJSON`、`HistoryConfig.GoString`、`HistoryConfig.String`、`IntradayConfig.GoString`、`IntradayConfig.String`、`MonitorConfig.GoString`、`MonitorConfig.String`、`ReportedQA.Answer`、`ReportedQA.GoString`、`ReportedQA.Question`、`ReportedQA.String`
- 常量 `CompanyAnnouncements`、`InteractiveQA`、`Level2Trades`、`NameChanges`、`NewShares`、`STFlags`、`Shanghai`、`Shenzhen`、`Source`、`StockBasics`、`Suspensions`
- 变量 `ErrAmbiguousAnswer`、`ErrMonitorCoverage`、`ErrNotReady`、`ErrPageBoundary`、`ErrStockHistory`

### [`moomoo`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/moomoo) · 15 项

- 类型 `Bounds`、`Buyback`、`BuybackQuery`、`Config`、`Ticker`、`TickerQuery`
- 函数 `BuybackEndpoint`、`NewClient`、`NewTickerClient`、`TickerEndpoint`
- 方法 `Config.GoString`、`Config.String`
- 常量 `Source`
- 变量 `ErrConflict`、`ErrUnversioned`

### [`nbp`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/nbp) · 2 项

- 类型 `Gold`
- 函数 `ReadGold`

### [`nbs`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/nbs) · 44 项

- 类型 `AnnualCredit`、`AnnualCreditQuery`、`AnnualPoint`、`Bulletin`、`Config`、`Definition`、`IndicatorQuery`、`NewsCheckpoint`、`NewsPage`、`NewsQuery`、`Observation`、`Point`
- 类型（续） `ReleaseQuery`、`Report`、`ReportKind`、`Series`、`Version`
- 函数 `AnnualCreditEndpoint`、`IndicatorEndpoint`、`NewClient`、`NewsChanges`、`NewsEndpoint`、`ParseNewsCheckpoint`、`ReleaseEndpoint`
- 方法 `Config.GoString`、`Config.String`、`NewsCheckpoint.GoString`、`NewsCheckpoint.MarshalBinary`、`NewsCheckpoint.String`
- 常量 `CPI`、`CPIMoM`、`CPIYoY`、`GDPCurrent`、`GDPFinal`、`GDPPreliminary`、`GDPRevision`、`GDPYoY`、`ManufacturingPMI`、`NonManufacturingPMI`、`PMI`、`PPI`
- 常量（续） `PPIMoM`、`PPIYoY`、`Source`

### [`nbs/nsdp`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/nbs/nsdp) · 20 项

- 类型 `Config`、`Observation`、`Query`、`Series`
- 函数 `Endpoint`、`NewClient`
- 方法 `Config.GoString`、`Config.String`
- 常量 `CPIBase2025`、`ClaimsOnNonFinancialSectors`、`ClaimsOnOtherFinancialSectors`、`DomesticCredit`、`GDPQuarterConstant2025`、`GDPQuarterCurrent`、`GDPQuarterIndex`、`M1`、`M2`、`NetClaimsOnGeneralGovernment`、`PPIBase2025`、`Source`

### [`nbu`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/nbu) · 14 项

- 类型 `Config`、`Metal`、`Query`、`Reference`
- 函数 `NewClient`、`ReferenceEndpoint`
- 方法 `Config.GoString`、`Config.String`
- 常量 `Gold`、`Market`、`Palladium`、`Platinum`、`Silver`、`Source`

### [`overseas`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/overseas) · 5 项

- 类型 `CloseRequest`、`ReportedClose`
- 函数 `LatestRegular`、`ReportedCloseEndpoint`
- 变量 `ErrMissingClose`

### [`quantsonar`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/quantsonar) · 126 项

- 类型 `AnalystQuery`、`AnalystReport`、`BusinessLine`、`BusinessQuery`、`Concept`、`ConceptMember`、`ConceptMemberQuery`、`ConceptMetrics`、`ConceptQuery`、`Config`、`ConnectFundReport`、`ConnectHoldingQuery`
- 类型（续） `ConnectHoldingReport`、`DisclosureDate`、`DisclosureDateQuery`、`Dividend`、`DividendQuery`、`ETFDailyQuery`、`ETFHolding`、`ETFNAV`、`ETFPortfolioQuery`、`ETFQuery`、`ETFReference`、`ETFSize`
- 类型（续） `Express`、`Forecast`、`FundamentalQuery`、`HolderCount`、`HolderQuery`、`HolderTrade`、`HolderTradeQuery`、`IndexBar`、`IndexQuery`、`IndexWeight`、`IndicatorQuery`、`Industry`
- 类型（续） `IndustryQuery`、`LimitEntry`、`LimitListQuery`、`LimitType`、`MetricRow`、`MoneyFlow`、`MoneyFlowQuery`、`OrderBand`、`Product`、`Report`、`ReportField`、`ReportQuery`
- 类型（续） `StockReference`
- 函数 `AnalystReportEndpoint`、`BalanceSheetEndpoint`、`BusinessEndpoint`、`CashFlowStatementEndpoint`、`ConceptEndpoint`、`ConceptMemberEndpoint`、`ConceptMetricsEndpoint`、`ConnectFundsEndpoint`、`DisclosureDateEndpoint`、`DividendEndpoint`、`ETFEndpoint`、`ETFNAVEndpoint`
- 函数（续） `ETFPortfolioEndpoint`、`ETFSizeEndpoint`、`ExpressEndpoint`、`ForecastEndpoint`、`FundamentalEndpoint`、`HolderCountEndpoint`、`HolderTradeEndpoint`、`IncomeStatementEndpoint`、`IndexDailyEndpoint`、`IndexWeightEndpoint`、`IndicatorEndpoint`、`IndustryEndpoint`
- 函数（续） `LimitListEndpoint`、`MoneyFlowEndpoint`、`NewClient`、`NorthboundHoldingsEndpoint`、`SouthboundHoldingsEndpoint`、`StockReferenceEndpoint`
- 方法 `Config.GoString`、`Config.String`、`Report.ConfirmedSheet`
- 常量 `AnalystReports`、`BalanceSheets`、`BlockTrades`、`CashFlowStatements`、`ConceptMembers`、`Concepts`、`ConnectFunds`、`DisclosureDates`、`Dividends`、`ETFNetValues`、`ETFPortfolios`、`ETFSizes`
- 常量（续） `ETFs`、`ExpressReports`、`Forecasts`、`Fundamentals`、`HolderCounts`、`HolderTrades`、`IncomeStatements`、`IndexDaily`、`IndexWeights`、`Indicators`、`Industries`、`LimitBroken`
- 常量（续） `LimitDown`、`LimitLists`、`LimitUp`、`MainBusiness`、`Margins`、`MoneyFlows`、`NorthboundHoldings`、`Source`、`SouthboundHoldings`、`Stocks`、`TopInst`、`TopList`
- 变量 `ErrConceptBasis`、`ErrConnectBasis`、`ErrETFStatus`、`ErrLimitCoverage`、`ErrUnverifiedConcepts`、`ErrUnverifiedETFs`、`ErrUnverifiedIndexWeights`、`ErrUnverifiedIndustries`

### [`ricequant`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/ricequant) · 19 项

- 类型 `Config`、`FixingQuery`、`Product`、`ReportedFixing`、`ReportedStatus`、`ReportedWarning`、`StatusQuery`
- 函数 `FixingEndpoint`、`NewClient`、`StatusEndpoint`、`WarningEndpoint`
- 方法 `Config.GoString`、`Config.String`、`ReportedFixing.Convert`
- 常量 `CNYFixings`、`Source`、`StatusChanges`、`WarningChanges`
- 变量 `ErrHistory`

### [`sfc`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/sfc) · 13 项

- 类型 `Change`、`Circular`、`Config`、`Query`
- 函数 `Changes`、`CircularEndpoint`、`NewClient`
- 方法 `Circular.GoString`、`Circular.String`、`Config.GoString`、`Config.String`
- 常量 `Copyright`、`Source`

### [`sparkdata`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/sparkdata) · 19 项

- 类型 `Config`、`HaltQuery`、`Issuance`、`IssuanceQuery`、`MarginMarket`、`MarginMarketQuery`、`ReportedHalt`
- 函数 `HaltEndpoint`、`IssuanceEndpoint`、`MarginMarketEndpoint`、`NewClient`、`NewHaltClient`、`NewMarginDetailClient`、`NewMarginMarketClient`
- 方法 `Config.GoString`、`Config.String`
- 常量 `Source`
- 变量 `ErrCoverage`、`ErrHaltHistory`

### [`stock/sh2`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/stock/sh2) · 19 项

- 类型 `Config`、`Counts`、`File`、`Input`、`Issue`、`Layout`、`Stream`
- 函数 `Read`
- 方法 `(*File).Client`、`(*File).Counts`、`(*File).Streams`、`Issue.Error`、`Issue.Unwrap`
- 常量 `FpTradeTick`、`Source`、`StockTick`、`Tick`
- 变量 `ErrLayout`、`ErrUnconfirmed`

### [`subscription`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/subscription) · 52 项

- 类型 `BufferResult`、`Buffered`、`Connect`、`Connection`、`Delivery`、`Event`、`Interruption`、`Ordering`、`Path`、`Phase`、`Position`、`Provider`
- 类型（续） `Receipt`、`Recovery`、`Report`、`Request`、`SequenceState`、`SequenceWindow`、`Subscription`、`TickFlowConfig`
- 函数 `NewProvider`、`NewTickFlow`
- 方法 `(*Buffered).Events`、`(*Buffered).Wait`、`(*Provider).Check`、`(*Provider).Consume`、`(*Provider).Paths`、`(*Provider).Subscribe`、`(*SequenceWindow).Observe`、`(*Subscription).Buffer`、`(*Subscription).Close`、`(*Subscription).Done`、`(*Subscription).Next`、`TickFlowConfig.GoString`
- 方法（续） `TickFlowConfig.String`
- 常量 `First`、`Jump`、`Late`、`NextNumber`、`OrderBook`、`OutsideWindow`、`Quotes`、`Replay`、`Restart`、`Snapshot`、`Unknown`、`Unsequenced`
- 常量（续） `Update`
- 变量 `ErrClosed`、`ErrReading`、`ErrSlowConsumer`、`Stop`

### [`taifex`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/taifex) · 15 项

- 类型 `Config`、`Key`、`Product`、`Query`、`Report`、`Session`
- 函数 `DailyEndpoint`、`NewClient`
- 方法 `Config.GoString`、`Config.String`
- 常量 `AfterHours`、`Brent`、`Gold`、`Regular`、`Source`

### [`tickflow/realtime`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/tickflow/realtime) · 10 项

- 类型 `Depth`、`Level`、`Message`、`Quote`、`Reported`、`Units`
- 函数 `Decode`、`DecodeETFQuote`、`Symbol`
- 方法 `Units.Validate`

### [`top369`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/top369) · 26 项

- 类型 `Config`、`FlowBand`、`FlowPosition`、`FlowQuery`、`FlowRankQuery`、`FlowRanking`、`Product`、`SectorFlow`、`System`
- 函数 `CompareSectorFlows`、`ConceptFlowEndpoint`、`IndustryFlowEndpoint`、`NewClient`
- 方法 `Config.GoString`、`Config.String`、`SectorFlow.MemberQuery`
- 常量 `ConceptFlows`、`EMConcept`、`EMIndustry`、`IndustryFlows`、`Source`、`THSConcept`、`THSIndustry`
- 变量 `ErrFlowCoverage`、`ErrFlowOrder`、`ErrNetDifference`

### [`treasury`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/treasury) · 13 项

- 类型 `Config`、`Curve`、`Observation`、`Query`
- 函数 `NewClient`、`NominalEndpoint`、`RealEndpoint`
- 方法 `Config.GoString`、`Config.String`
- 常量 `Market`、`NominalPar`、`RealPar`、`Source`

### [`usgs`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/usgs) · 10 项

- 类型 `Config`、`Document`、`Entry`、`Report`
- 函数 `AnnualEndpoint`、`NewClient`、`OpenPDF`
- 方法 `(*Report).UnmarshalJSON`、`Entry.LandingPage`
- 常量 `Source`

## 受嵌入和别名影响的调用

下列选择器已随嵌入字段或通用方法增加。上文只按直接声明计数。

- [`equity`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/equity) 中的 `Buyback.Collected`、`Buyback.Withdrawn`、`BuybackProgress.Collected`、`BuybackProgress.Withdrawn`、`HoldingChange.Collected`、`HoldingChange.Withdrawn`、`Pledge.Collected`、`Pledge.Withdrawn`、`PledgePosition.Collected`、`PledgePosition.Withdrawn`、`Trade.Collected`、`Trade.Withdrawn`。
- [`heat`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/heat) 中的 `Membership.Collected`。
- [`index`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/index) 中的 `Valuation.PE`。
- [`news`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/news) 中的 `Item.Regulation`。
- [`sector`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/sector) 中的 `Archive.Collected`、`RankingDay.Collected`、`View.Collected`。
- [`security`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/security) 中的 `IPORecord.Collected`、`IPORecord.Instrument`、`IPORecord.IssueCode`、`IPORecord.SubscriptionCode`。
- [`stock/adjust`](https://github.com/SisyphusSQ/guanchao-go/tree/69dcbcbc62b95c80be73a373e9acfbcf6a997e61/stock/adjust) 中的 `Step.Distribution`。
- `(*stock.EventSource[Q, I]).RegisterFor` 是一个直接方法。工具还列出 `BookRequest, BookInput`、`EventWindow, TradeDetail` 和 `TradeRequest, TradeInput` 三种实例。
- `flow` 的两种公开类型别名可通过 `(*ConnectSource).RegisterFor` 和 `(*SecurityFlowSource).RegisterFor` 声明环境。
