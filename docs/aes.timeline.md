# timeline

0000.0s  scene: 晚自习里的 AES 第一课 / AES 入门：一轮里到底发生了什么
0000.0s  Scene: 晚自习快结束前，几个人临时围在白板前听林老师讲 AES。学生都还没系统学过 AES，只知道它和加密有关。场景运行时负责发言权：老师推进共识任务，学生在短反应窗口里根据自己的生活记忆、疑问和当下情绪插话。
0000.0s  Scene: 共识事项：5 个小节需要推进。
0001.9s  林老师 think llm output
{"summary": "得先抛生活类比再立刻落回术语，防弃课","urgency": 0.9,"should_react": true}

0005.7s  林老师 speak gate passed: 用生活类比讲Sbox
0005.7s  林老师: 好，S-box 你们可以把它想象成一本"替换字典"。比如你在食堂打饭，师傅给你一张纸条写着"3号窗口"，但你走到3号窗口发现已经换成红烧肉了——纸条上的号码被偷偷换掉了。S-box 干的也是类似的事：它拿输入字节当索引，翻字典找到另一个字节，然后输出那个字节。为什么要做这一步？因为加密最怕规律太明显，一换之后，字节之间的关系就乱掉了，攻击者猜不出规律。
0005.7s  reaction open: task=sbox max=1
0007.0s  唐糖 think llm output
{"summary": "食堂纸条换窗口，像换座位游戏","urgency": 0.7,"should_react": true}

0007.0s  安然 think llm output
{"summary": "替换字典像小时候的暗号游戏", "urgency": 0.4, "should_react": false}

0007.2s  郝锐 think llm output
{"summary": "猜数字换规则，推理全废，sbox 是不是就干这个？", "urgency": 0.8, "should_react": true}

0009.1s  安然 speak gate passed: 对类比有疑问
0009.1s  安然: 所以这个字典是固定的还是每次加密都变？如果大家都用同一本字典，那攻击者不是也知道怎么翻了？
0009.1s  reaction used: 1/1
0009.1s  reaction closed: task=sbox used=1/1
0009.3s  唐糖 speak gate passed: 类比有趣先记下
0009.3s  唐糖 note: 林老师说S-box像食堂换窗口的纸条，这个类比挺形象的。我理解它就是用一张固定的替换表，把每个可能的字节值映射到另一个字节值，让数据变得难以预测。
0009.9s  郝锐 speak gate cut: reaction_expired
0010.2s  林老师 think llm output
{
  "summary": "类比讲完了，赶紧切术语",
  "urgency": 0.6,
  "should_react": false
}

0013.2s  林老师 speak gate passed: 回答安然问题
0013.2s  林老师: 固定的，安然。AES规范里写死了S-box的映射表，全世界用同一本字典。但你不必担心，因为这本字典本身设计得很巧妙——它让字节之间的对应关系变得非常混乱，而且后面还有好几层"乱上加乱"的操作，光知道字典也推不出密钥。
0013.2s  reaction open: task=sbox max=1
0015.9s  唐糖 think llm output
{"summary": "字典像食堂纸条换窗口", "urgency": 0.6, "should_react": true}

0015.9s  安然 think llm output
{"summary": "固定字典还乱上加乱，像暗号本加密码锁", "urgency": 0.7, "should_react": false}

0016.1s  郝锐 think llm output
{"summary": "字典固定还怕被翻，乱上加乱是什么鬼", "urgency": 0.7, "should_react": true}

0018.0s  安然 speak gate passed: 对固定字典有疑问
0018.0s  安然: 那攻击者拿到一对明文和密文，对着字典反推，是不是就能猜出中间步骤了？
0018.0s  reaction used: 1/1
0018.0s  reaction closed: task=sbox used=1/1
0018.4s  林老师 think llm output
{"summary": "类比讲完了，赶紧落术语", "urgency": 0.9, "should_react": true}

0018.5s  郝锐 speak gate cut: reaction_expired
0018.7s  唐糖 speak gate passed: 理解S-box固定设
0018.7s  唐糖 note: 原来S-box是固定的字节替换表，跟我想的加密字典有点像，但关键是它设计得乱，加上后面还有好几层操作，所以光知道表也推不出密钥。这点记住了。
0021.3s  林老师 speak gate passed: 收束当前小节
0021.3s  林老师: 好，安然这个问题问得好——但那是整个AES流程一起防的事，光靠S-box一本字典确实不够。S-box的任务就是制造混乱，让字节之间看不出简单关系，这已经讲清楚了。我们进入下一小节：密钥扩展——一把原始钥匙会派生出每一轮要用的小钥匙。
0024.1s  安然 think llm output
{"summary": "钥匙拆成小清单", "urgency": 0.6, "should_react": false}

0024.2s  郝锐 think llm output
{"summary": "钥匙派生小钥匙，是不是每轮换锁芯", "urgency": 0.7, "should_react": true}

0024.6s  唐糖 think llm output
{"summary": "钥匙变出一串小钥匙，像宿舍钥匙扣","urgency": 0.3, "should_react": false}

0026.7s  安然 note: 密钥扩展：从一把原始钥匙派生出每一轮要用的小钥匙。我想到的问题：派生规则是不是也像S-box一样是固定的？如果派生过程太简单，攻击者拿到一轮的密钥是不是就能推算出其他轮？先记下来，等林老师讲到细节再问。
0027.0s  郝锐 note: 哦，所以不是换锁芯，是拿一把钥匙变出好几把不同的钥匙，每一轮换一把。那原始钥匙本身其实每轮也在用？还是说派生完就收起来了？先记着，后面再问。
0027.2s  唐糖 note: 哦，密钥扩展就是把一把主钥匙变出一串小钥匙，每轮用一把。有点像宿舍楼大门钥匙串上挂着一堆房间钥匙，虽然都是从同一把母钥匙配出来的，但每个房间的钥匙都不一样。
0027.5s  林老师 think llm output
{
  "summary": "类比得找生活里钥匙串派生",
  "urgency": 0.7,
  "should_react": true
}

0031.0s  林老师 speak gate passed: 推进密钥扩展小节
0031.0s  林老师: 好，密钥扩展。原始密钥只有一把，但AES要跑10轮，每一轮都需要一把不同的小钥匙。怎么做到？想象一串钥匙扣——你有一把主钥匙，然后把它拧一下、转一下，就变出一把新钥匙，再拧一下又变出一把。密钥扩展做的就是这件事：用原始密钥当种子，通过一套固定的规则，依次派生出每一轮要用的小钥匙。每一轮的小钥匙长度和原始密钥一样，但内容完全不同。
0031.0s  reaction open: task=key-expansion max=1
0032.7s  郝锐 think llm output
{"summary": "拧一下变一把，那每轮是不是相当于换锁芯", "urgency": 0.7, "should_react": false}

0033.1s  唐糖 think llm output
{"summary": "拧钥匙变新钥匙 像宿舍楼串钥匙扣", "urgency": 0.6, "should_react": true}

0033.4s  安然 think llm output
{
  "summary": "钥匙转一转变新钥匙，像配钥匙机",
  "urgency": 0.4,
  "should_react": false
}

0034.8s  郝锐 speak gate passed: 类比联想有趣
0034.8s  郝锐: 拧一下变一把，那每轮是不是相当于换锁芯？但钥匙齿形是慢慢变的还是跳着变的？
0034.8s  reaction used: 1/1
0034.8s  reaction closed: task=key-expansion used=1/1
0035.2s  唐糖 speak gate cut: reaction_expired
0035.7s  林老师 think llm output
{
  "summary": "类比讲完该落术语了",
  "urgency": 0.7,
  "should_react": false
}

0035.9s  安然 speak gate passed: 类比配钥匙机
0035.9s  安然 note: 钥匙拧一下变一把新的，那原始密钥本身也是某种"母钥匙"——每次派生都是基于上一把的结果，还是说每次都回到底层密钥重新算？林老师没说清楚是链式派生还是星型派生。先记下来，后面看看会不会讲。
0038.8s  林老师 speak gate passed: 回答郝锐，收束小节
0038.8s  林老师: 跳着变的，郝锐。每一轮的小钥匙跟上一轮没有连续渐变关系，而是通过一个叫“轮常数”的东西加进去，让派生结果产生跳跃。你可以理解为：你拧一下主钥匙，它直接弹出一把完全不同的新钥匙。这样攻击者就算拿到一轮的钥匙，也推不出下一轮。好，密钥扩展这一块讲清楚了。接下来我们进入下一小节：ShiftRows——把状态矩阵的行错开，先改变位置关系。
0041.2s  安然 think llm output
{"summary": "错开行是在矩阵里换位置", "urgency": 0.3, "should_react": false}

0041.2s  郝锐 think llm output
{"summary": "拧钥匙跳着变，移位是不是也跳着来", "urgency": 0.5, "should_react": false}

0041.7s  唐糖 think llm output
{"summary": "错开行？像排队时每人往旁边挪一格", "urgency": 0.3, "should_react": false}

0043.5s  郝锐 note: ShiftRows 错开行——跳着变还是像排队报数那样依次错？跟密钥扩展的跳跃有点像，但一个是纵向派生钥匙，一个是横向打乱位置。先记下，等后面有机会再问。
0043.8s  林老师 think llm output
{
  "summary": "得先抛生活类比再立刻落回术语",
  "urgency": 0.6,
  "should_react": true
}

0044.1s  安然 note: ShiftRows 听起来是把矩阵的行错开位置——但错开之后，原来在同一列的数据会跑到不同列里去，这样后面轮密钥加的时候，同一列的数据就不会被同一把小钥匙加密了。不过具体怎么错、错几位，等老师展开讲。
0044.7s  唐糖 note: ShiftRows像是在排队时每人往旁边挪一格——但第0行不动，第1行左移1格，第2行左移2格，第3行左移3格。这样原来在同一列的数据就被打散到不同列了，为下一步的列混合做准备。
0047.3s  林老师 speak gate passed: 讲清ShiftRow
0047.3s  林老师: 好，ShiftRows这个名字很直白——就是把状态矩阵的行错开。你们想象一下，有一张4×4的方格纸，每行四个格子。第一行不动，第二行整体往左挪一格，第三行挪两格，第四行挪三格。挪完之后，原来在同一列的数据就散到不同列去了。为什么要干这个？因为S-box只改了每个字节的值，但没换它们的位置；如果位置一直不变，那攻击者就能按列来分析规律。ShiftRows一错开，列跟列之间就串起来了，你想单独破解某一列就难多了。
0047.3s  reaction open: task=shift-rows max=1
0049.5s  安然 think llm output
{
  "summary": "挪格子像拼图错位，别又填错",
  "urgency": 0.6,
  "should_react": false
}

0050.0s  郝锐 think llm output
{"summary": "挪格子防列分析，跟打翻墨水一样扩散开", "urgency": 0.7, "should_react": false}

0050.1s  唐糖 think llm output
{"summary": "挪格子像排队往旁边滑一格", "urgency": 0.6, "should_react": false}

0051.7s  唐糖 speak gate passed: 理解行移位作用
0051.7s  唐糖 note: 原来ShiftRows就是把数据打散到不同列，这样攻击者就不能按列单独破解了。林老师讲得挺清楚。
0051.9s  安然 speak gate passed: 对错位有图像联想
0051.9s  安然: 那挪完以后，原来第一列的数据是不是就散到所有列去了？这样后面再做列混合的时候，效果就相当于每个字节都跟其他列的字节混在一起了？
0051.9s  reaction used: 1/1
0051.9s  reaction closed: task=shift-rows used=1/1
0052.2s  郝锐 speak gate cut: reaction_expired
0052.3s  林老师 think llm output
{"summary": "类比讲完，落术语，ShiftRows错开位置防列分析", "urgency": 0.7, "should_react": true}

0055.6s  林老师 speak gate passed: 回答安然后收束
0055.6s  林老师: 没错，安然，你说得很到位。ShiftRows 一错开，原来同一列的四个字节就飞到了不同列，这样接下来 MixColumns 做列混合时，每一列的运算都会混入来自不同原始列的字节，影响就像水波纹一样扩散到整个矩阵。这正是 AES 设计的精髓：先换位，再混合，让每个输出字节都依赖于所有输入字节。好，ShiftRows 这一块讲清楚了。接下来我们进入下一小节：MixColumns——把每一列的字节搅在一起，让影响扩散。
0057.7s  安然 think llm output
{"summary": "MixColumns还没讲，搅在一起扩散，像和面时水渗进去", "urgency": 0.3, "should_react": false}

0057.9s  郝锐 think llm output
{
  "summary": "打翻墨水的扩散又要来了？",
  "urgency": 0.6,
  "should_react": false
}

0058.5s  唐糖 think llm output
{"summary": "搅果汁分不开，字节也搅在一起？","urgency": 0.4,"should_react": false}

0060.2s  郝锐 note: 林老师把MixColumns比作“把每一列的字节搅在一起”，结合安然之前的提问，这应该是ShiftRows之后的关键步骤——错位后的列混合会让单个字节的改变像打翻墨水一样扩散到整个状态矩阵，实现AES的“扩散”效果。
0060.4s  林老师 think llm output
{
  "summary": "安然把ShiftRows和MixColumns串起来了，正好接上",
  "urgency": 0.6,
  "should_react": true
}

0060.5s  安然 note: MixColumns在ShiftRows之后，把错开后的各列字节进一步混合。之前我提到过“散到所有列”后做列混合，效果就是每个字节都依赖多个列的数据，扩散效应更强。这个设计确实环环相扣。
0060.6s  唐糖 note: ShiftRows把原列打散，MixColumns再搅拌——这样每个输出字节都依赖所有输入字节，攻击者无法按列逐个破解。设计逻辑是先换位再混合，形成扩散效应。
0064.0s  林老师 speak gate passed: 讲清列混合核心
0064.0s  林老师: 好，MixColumns。现在状态矩阵的字节已经被ShiftRows打散到不同列了，MixColumns要做的就是：把每一列的四个字节当成一个整体，用一套固定的数学公式重新组合。具体来说，就是每个新字节都由当前列四个旧字节按不同权重混合计算出来。你可以想象成一杯鸡尾酒：原来杯子里有四种原料，你按固定配方重新调配，每一口喝到的都是四种原料的混合。这样做的效果是——原本一个字节的变化，经过MixColumns会扩散到同列的其他三个字节，再结合ShiftRows的位置打散，最终整个矩阵的任何一个字节改变都能影响到所有字节。
0064.0s  reaction open: task=mix-columns max=1
0065.9s  安然 think llm output
{
  "summary": "鸡尾酒混四种原料，一杯喝到全部味道",
  "urgency": 0.3,
  "should_react": false
}

0066.2s  郝锐 think llm output
{"summary": "又混合？这跟打翻墨水那次一样，一滴染一片", "urgency": 0.5, "should_react": false}

0066.9s  唐糖 think llm output
{"summary": "鸡尾酒搅完颜色全混了","urgency": 0.5,"should_react": false}

0068.3s  安然 speak gate passed: 确认鸡尾酒类比
0068.3s  郝锐 speak gate passed: 对鸡尾酒比喻有疑问
0068.3s  安然: 所以MixColumns就是把一列的四个字节像鸡尾酒一样重新调配，每个新字节都混了四种原料，这样任何一个字节变了，整杯酒的味道都会变——但我想确认一下，调配的配方是固定的吗？还是每轮都不一样？
0068.3s  reaction used: 1/1
0068.3s  reaction closed: task=mix-columns used=1/1
0068.6s  林老师 think llm output
{"summary":"类比讲完，该落术语了","urgency":0.7,"should_react":false}

0068.6s  唐糖 speak gate cut: reaction_expired
0071.6s  林老师 speak gate passed: 回答安然确认配方
0071.6s  林老师: 配方是固定的，每一轮都用同一套数学公式。你可以理解为这杯鸡尾酒的调法从头到尾都不变，变的是每一轮杯子里装的原料——因为前面的ShiftRows已经把不同列的字节换过来了。好，MixColumns这一块讲清楚了。接下来我们进入下一小节：AddRoundKey——把这一轮的小钥匙和当前状态合进去。
0074.1s  安然 think llm output
{
  "summary": "钥匙和状态合在一起，像最后浇酱汁",
  "urgency": 0.3,
  "should_react": false
}

0074.4s  郝锐 think llm output
{
  "summary": "加钥匙，是不是最后一道防线",
  "urgency": 0.6,
  "should_react": false
}

0075.9s  唐糖 think llm output
{
  "summary": "钥匙加进去 像往搅拌碗里撒盐",
  "urgency": 0.5,
  "should_react": false
}

0076.8s  林老师 think llm output
{"summary": "类比讲完该落术语了，生活类比就位","urgency": 0.7,"should_react": true}

0077.5s  安然 note: 听完林老师对MixColumns的讲解，我理解了它和ShiftRows是配合使用的：先打散位置，再混合数值，这样任何一个字节的变化最终都会扩散到整个矩阵。关于AddRoundKey，林老师还没开始讲，但我猜它就是把这一轮派生出来的小钥匙和混合后的状态按位合在一起，像给鸡尾酒最后加一道调味酱汁——钥匙决定了这轮最终的味道。
0077.6s  郝锐 note: AddRoundKey 就是把轮密钥和当前状态做异或，相当于在锁芯里再插一把一次性钥匙。之前林老师说密钥扩展是跳跃式派生，那这一步就是实际“上锁”的动作。MixColumns 已经让数据扩散了，AddRoundKey 再把密钥加进去，等于给扩散后的数据加了一层密码学上的保护。
0079.9s  唐糖 note: 听到林老师讲完密钥扩展、ShiftRows和MixColumns，现在要讲AddRoundKey了。我理解这一步就是把这一轮派生出来的小钥匙和当前打散混合后的状态矩阵结合，有点像最后一步调味——S-box改了值，ShiftRows换了位置，MixColumns混了列，最后用钥匙锁住结果。这样每轮都完整地完成了“替换-移位-混合-加钥”四个动作。如果钥匙是跳着变的，那每轮加进去的“调味料”都不一样，攻击者就算知道配方也猜不出下一轮的味道。
0081.0s  林老师 speak gate passed: 讲解AddRound
0081.0s  林老师: 好，AddRoundKey。前面我们把字节替换了，位置打散了，列也混合了，但还缺一样东西——钥匙。没有钥匙，前面所有操作都是公开的，谁都能算。AddRoundKey做的就是：把这一轮的小钥匙跟当前状态矩阵按位异或，每个字节跟对应的密钥字节做一次XOR。XOR的特性是——同一个数做两次就回到原样，所以加解密共用同一套硬件，只是顺序反着走。你可以想象成给箱子再上一把锁，这把锁的钥匙跟前面所有步骤都不同，而且每一轮都不一样。这就是AES里“密钥”真正发挥作用的地方。
0081.0s  reaction open: task=add-round-key max=1
0082.9s  安然 think llm output
{
  "summary": "钥匙最后浇上去，像酱汁封住味道",
  "urgency": 0.6,
  "should_react": false
}

0083.8s  郝锐 think llm output
{"summary": "最后一把锁，是不是就防伪造", "urgency": 0.6, "should_react": false}

0083.8s  唐糖 think llm output
{
  "summary": "锁上加锁 每轮换新钥匙",
  "urgency": 0.7,
  "should_react": false
}

0085.4s  安然 speak gate passed: 确认XOR加解密特性
0085.4s  安然: 所以XOR加解密共用同一套硬件的意思是说，解密的时候只要把密钥顺序倒过来，再对每个字节做一次XOR就能恢复原状？
0085.4s  reaction used: 1/1
0085.4s  reaction closed: task=add-round-key used=1/1
0085.6s  林老师 think llm output
{"summary": "锁上加锁，每一轮钥匙不同", "urgency": 0.7, "should_react": false}

0086.3s  唐糖 speak gate cut: reaction_expired
0087.1s  郝锐 speak gate passed: 理解XOR与密钥作用
0087.1s  郝锐 note: 记一下：AddRoundStep 就是每轮给状态矩阵加一把专属小锁，用 XOR 实现。XOR 加解密互逆的特性很巧妙，这样加解密电路可以复用。林老师说的“给箱子再上一把锁”这个比喻挺好懂的——前面 S-box、ShiftRows、MixColumns 都是公开操作，没有密钥参与，只有这一步才真正把密钥嵌进去。
0088.4s  林老师 speak gate passed: 讲AddRoundK
0088.4s  林老师: 对，安然，你说得完全正确。XOR 的特性就是两次异或回到原样，所以加密时用密钥 K1 异或，解密时只要用同样的 K1 再异或一次就能恢复。AES 的整个解密流程就是把加密步骤倒过来，密钥也倒着用，每一步都靠 XOR 这个可逆性还原。好，AddRoundKey 这一块讲清楚了。
0088.4s  Scene: 场景任务完成，runtime 可以关闭。
