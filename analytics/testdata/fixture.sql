INSERT INTO generation VALUES (5, '2026-01-15', 'JPY', 0);
INSERT INTO record_fields VALUES
 ('b26','book','config/book.yaml',-1,'{"large":9007199254740993,"nothing":null}','{"/large":"9007199254740993","/nothing":"null"}'),
 ('b26','asset','assets/2026/equipment.md',-1,'{"amount":9007199254740993,"nothing":null,"items":[1,2]}','{"/amount":"9007199254740993","/nothing":"null","/items":"[1,2]","/items/0":"1","/items/1":"2"}'),
 ('b26','asset','assets/2026/string.md',-1,'{"amount":"9007199254740993"}','{"/amount":"\"9007199254740993\""}'),
 ('excluded','asset','assets/2026/private.md',-1,'{"amount":999999}','{"/amount":"999999"}'),
 ('b26','journal_line','journals/fields.md',0,'{"line\nkey":1e-400,"fraction":0.1,"amount":9007199254740993,"items":[1,2],"x''); DROP TABLE record_fields; --":"literal"}','{"/line\nkey":"1e-400","/fraction":"0.1","/amount":"9007199254740993","/items":"[1,2]","/items/0":"1","/items/1":"2","/x''); DROP TABLE record_fields; --":"\"literal\""}'),
 ('b26','journal_line','journals/fields.md',1,'{"fraction":0.1,"amount":null}','{"/fraction":"0.1","/amount":"null"}'),
 ('b26','journal_line','journals/fields.md',2,'{"fraction":2e308}','{"/fraction":"2e308"}'),
 ('b26','journal_line','journals/fields.md',3,'{"fraction":1e308,"amount":"7"}','{"/fraction":"1e308","/amount":"\"7\""}'),
 ('b26','journal_line','journals/fields.md',4,'{"fraction":1e308,"amount":1.5}','{"/fraction":"1e308","/amount":"1.5"}'),
 ('b26','journal_line','journals/fields.md',5,'{"fraction":"0.1","amount":[1,2]}','{"/fraction":"\"0.1\"","/amount":"[1,2]","/amount/0":"1","/amount/1":"2"}'),
 ('b26','journal_line','journals/fields.md',6,'{"fraction":null,"amount":7}','{"/fraction":"null","/amount":"7"}'),
 ('b26','journal_line','journals/fields.md',7,'{"fraction":1e-400,"amount":7}','{"/fraction":"1e-400","/amount":"7"}'),
 ('excluded','journal_line','journals/fields.md',0,'{"amount":999999}','{"/amount":"999999"}');
INSERT INTO sources VALUES ('b25','Personal',2025,'1','2025-11-01','2026-01-01'), ('b26','Personal',2026,'1','2026-01-01','2027-01-01');
INSERT INTO position_states VALUES
 ('b25','Assets:Fund','FUND','2025-11-01',0,'JPY',0,0,100,1000000,1000000,'JPY','asset','buy','2025-12-31','fifo',false),
 ('b26','Assets:Fund','FUND','2026-01-01',0,'JPY',0,0,100,1000000,1000000,'JPY','asset','opening','2026-12-31','fifo',false),
 ('b26','Assets:Fund','FUND','2026-01-02',0,'JPY',0,0,100,1200000,1000000,'JPY','asset','revaluation','2026-12-31','fifo',false),
 ('b26','Assets:Fund','FUND','2026-01-15',0,'JPY',0,0,75,750000,750000,'JPY','asset','sale','2026-12-31','fifo',false),
 ('b26','Assets:Cash','','2026-01-15',0,'JPY',0,0,0,325000,NULL,'JPY','asset','sale','2026-12-31','',false);
INSERT INTO prices VALUES ('FUND','JPY','2025-11-01',12000000000,'fixture'), ('FUND','JPY','2026-01-15',13000000000,'fixture');
